#!/usr/bin/env bash
# Assert that a correlated workflow produced the requested captured messages.
set -euo pipefail
set +x
# Do not export internal tracking variables if the caller enabled allexport.
set +a

# The optional report contains only static outcome text and a caller-supplied,
# restricted test name. Write an error first so an interrupted run cannot leave
# an earlier successful report at this path.
report_target=''
report_dir=''
report_name='messagepit-captures'
report_kind='error'
report_ready=false
observation_id=''

write_junit() (
	local state=$1 temporary suite detail
	umask 077
	if [[ -L $report_target || ( -e $report_target && ! -f $report_target ) ]]; then return 1; fi
	temporary=$(mktemp "$report_dir/.mim-devlab-junit.XXXXXXXX" 2>/dev/null) || return 1
	trap '[[ -z $temporary ]] || rm -f "$temporary"' EXIT
	case $state in
		pass)
			suite='<testsuite name="MIM DevLab captures" tests="1" failures="0" errors="0">'
			detail='' ;;
		timeout|unexpected)
			suite='<testsuite name="MIM DevLab captures" tests="1" failures="1" errors="0">'
			if [[ $state == timeout ]]; then
				detail='<failure>Expected captures were not found before the timeout.</failure>'
			else
				detail='<failure>Unexpected captures were detected in a forbidden channel.</failure>'
			fi ;;
		*)
			suite='<testsuite name="MIM DevLab captures" tests="1" failures="0" errors="1">'
			if [[ $state == cleanup ]]; then
				detail='<error>The observation could not be cleaned up.</error>'
			else
				detail='<error>Capture assertions could not complete safely.</error>'
			fi ;;
	esac
	printf '%s\n%s\n%s\n<testcase classname="mim.devlab" name="%s">\n%s\n%s\n' \
		'<?xml version="1.0" encoding="UTF-8"?>' '<testsuites>' "$suite" "$report_name" "$detail" \
		'</testcase></testsuite></testsuites>' >"$temporary" 2>/dev/null || return 1
	mv -f "$temporary" "$report_target" >/dev/null 2>&1 || return 1
	temporary=''
)

finish_assertions() {
	local result=$? state
	trap - EXIT INT TERM
	if [[ -n $observation_id ]]; then
		if ! fetch "${observation_url}/${observation_id}" DELETE cleanup ||
			[[ $fetch_status != 204 && $fetch_status != 404 ]]; then
			echo "Unable to clean up the MessagePit observation; it will expire." >&2
			report_kind=cleanup
			if (( result == 0 )); then result=1; fi
		fi
	fi
	if [[ $report_ready == true ]]; then
		state=$report_kind
		if (( result == 0 )); then state=pass; fi
		if ! write_junit "$state"; then
			echo "Unable to write the MessagePit JUnit report." >&2
			if (( result == 0 )); then result=1; fi
		fi
	fi
	if (( result == 0 )); then echo "MessagePit capture assertions passed."; fi
	exit "$result"
}
trap finish_assertions EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

if [[ -n ${MESSAGEPIT_JUNIT_REPORT:-} ]]; then
	case $MESSAGEPIT_JUNIT_REPORT in
		/*) report_target=$MESSAGEPIT_JUNIT_REPORT ;;
		*) report_target="./$MESSAGEPIT_JUNIT_REPORT" ;;
	esac
	report_dir=${report_target%/*}
	if [[ -z $report_dir ]]; then report_dir=/; fi
	invalid_report_name=false
	if [[ -n ${MESSAGEPIT_JUNIT_NAME:-} ]]; then
		if (export LC_ALL=C; [[ $MESSAGEPIT_JUNIT_NAME =~ ^[A-Za-z0-9_.-]{1,64}$ ]]); then
			report_name=$MESSAGEPIT_JUNIT_NAME
		else
			invalid_report_name=true
		fi
	fi
	if [[ -z ${report_target##*/} ]] || ! write_junit error; then
		echo "Unable to write the MessagePit JUnit report." >&2
		exit 2
	fi
	report_ready=true
	if [[ $invalid_report_name == true ]]; then
		echo "Invalid MessagePit JUnit test name." >&2
		exit 2
	fi
fi

for required in MESSAGEPIT_URL MESSAGEPIT_ENVIRONMENT_ID MESSAGEPIT_CORRELATION_ID; do
	if [[ -z ${!required-} ]]; then
		echo "Set $required" >&2
		exit 2
	fi
done
token=${MESSAGEPIT_TOKEN:-}
unset MESSAGEPIT_TOKEN
export -n token
allow_insecure_http=${MESSAGEPIT_ALLOW_INSECURE_HTTP:-0}
if [[ $allow_insecure_http != 0 && $allow_insecure_http != 1 ]]; then
	echo "MESSAGEPIT_ALLOW_INSECURE_HTTP must be 0 or 1." >&2
	exit 2
fi

expected_email=${MESSAGEPIT_EXPECT_EMAILS:-1}
expected_sms=${MESSAGEPIT_EXPECT_SMS:-0}
expected_webhooks=${MESSAGEPIT_EXPECT_WEBHOOKS:-0}
no_emails=${MESSAGEPIT_EXPECT_NO_EMAILS:-0}
no_sms=${MESSAGEPIT_EXPECT_NO_SMS:-0}
no_webhooks=${MESSAGEPIT_EXPECT_NO_WEBHOOKS:-0}
max_wait=${MESSAGEPIT_WAIT_SECONDS:-30}

# Each filter is optional. All filters for a channel must match the same record.
export MESSAGEPIT_EXPECT_EMAIL_SUBJECT=${MESSAGEPIT_EXPECT_EMAIL_SUBJECT:-}
export MESSAGEPIT_EXPECT_EMAIL_BODY=${MESSAGEPIT_EXPECT_EMAIL_BODY:-}
export MESSAGEPIT_EXPECT_EMAIL_TO=${MESSAGEPIT_EXPECT_EMAIL_TO:-}
export MESSAGEPIT_EXPECT_SMS_BODY=${MESSAGEPIT_EXPECT_SMS_BODY:-}
export MESSAGEPIT_EXPECT_SMS_TO=${MESSAGEPIT_EXPECT_SMS_TO:-}
export MESSAGEPIT_EXPECT_WEBHOOK_METHOD=${MESSAGEPIT_EXPECT_WEBHOOK_METHOD:-}
export MESSAGEPIT_EXPECT_WEBHOOK_PATH=${MESSAGEPIT_EXPECT_WEBHOOK_PATH:-}
export MESSAGEPIT_EXPECT_WEBHOOK_BODY=${MESSAGEPIT_EXPECT_WEBHOOK_BODY:-}

for value in "$expected_email" "$expected_sms" "$expected_webhooks"; do
	if ! [[ $value =~ ^(0|[1-9][0-9]{0,5}|1000000)$ ]]; then
		echo "Expected counts must be whole numbers from 0 to 1000000." >&2
		exit 2
	fi
done
if ! [[ $max_wait =~ ^(0|[1-9][0-9]{0,2})$ ]] || (( max_wait > 300 )); then
	echo "Wait time must be a whole number from 0 to 300 seconds." >&2
	exit 2
fi
for value in "$no_emails" "$no_sms" "$no_webhooks"; do
	if [[ $value != 0 && $value != 1 ]]; then
		echo "Absence expectations must be 0 or 1." >&2
		exit 2
	fi
done
# The normal default is one email. An explicit absence expectation overrides
# that default, but never overrides a caller's explicit positive expectation.
if [[ $no_emails == 1 && -z ${MESSAGEPIT_EXPECT_EMAILS:-} ]]; then expected_email=0; fi
for value in "$MESSAGEPIT_EXPECT_EMAIL_SUBJECT" "$MESSAGEPIT_EXPECT_EMAIL_BODY" "$MESSAGEPIT_EXPECT_EMAIL_TO" \
	"$MESSAGEPIT_EXPECT_SMS_BODY" "$MESSAGEPIT_EXPECT_SMS_TO" "$MESSAGEPIT_EXPECT_WEBHOOK_METHOD" \
	"$MESSAGEPIT_EXPECT_WEBHOOK_PATH" "$MESSAGEPIT_EXPECT_WEBHOOK_BODY"; do
	if (( ${#value} > 1024 )); then
		echo "Each content expectation must be at most 1024 characters." >&2
		exit 2
	fi
done
email_filtered=false
sms_filtered=false
webhook_filtered=false
if [[ -n $MESSAGEPIT_EXPECT_EMAIL_SUBJECT$MESSAGEPIT_EXPECT_EMAIL_BODY$MESSAGEPIT_EXPECT_EMAIL_TO ]]; then
	email_filtered=true
	if (( expected_email == 0 )); then expected_email=1; fi
fi
if [[ -n $MESSAGEPIT_EXPECT_SMS_BODY$MESSAGEPIT_EXPECT_SMS_TO ]]; then
	sms_filtered=true
	if (( expected_sms == 0 )); then expected_sms=1; fi
fi
if [[ -n $MESSAGEPIT_EXPECT_WEBHOOK_METHOD$MESSAGEPIT_EXPECT_WEBHOOK_PATH$MESSAGEPIT_EXPECT_WEBHOOK_BODY ]]; then
	webhook_filtered=true
	if (( expected_webhooks == 0 )); then expected_webhooks=1; fi
fi
if (( (no_emails == 1 && expected_email > 0) || (no_sms == 1 && expected_sms > 0) || (no_webhooks == 1 && expected_webhooks > 0) )); then
	echo "Cannot require and forbid captures in the same channel." >&2
	exit 2
fi
forbidden_total=$((no_emails + no_sms + no_webhooks))
if ! [[ $MESSAGEPIT_ENVIRONMENT_ID =~ ^[A-Za-z0-9_-]{1,128}$ ]] ||
	! [[ $MESSAGEPIT_CORRELATION_ID =~ ^[A-Za-z0-9._:-]{1,128}$ ]] ||
	[[ $MESSAGEPIT_CORRELATION_ID == "." || $MESSAGEPIT_CORRELATION_ID == ".." ]] ||
	{ [[ -n $token ]] && ! [[ $token =~ ^mpt_[A-Za-z0-9]+\.[A-Za-z0-9_-]{43}$ ]]; }; then
	echo "Invalid environment ID, correlation ID, or service credential." >&2
	exit 2
fi
# Reject userinfo, fragments and queries so the host cannot be confused with a path.
https_url='^https://(\[[0-9A-Fa-f:.]+\]|[A-Za-z0-9._-]+)(:[0-9]{1,5})?(/[^[:space:]?#]*)?$'
http_url='^http://(\[[0-9A-Fa-f:.]+\]|[A-Za-z0-9._-]+)(:[0-9]{1,5})?(/[^[:space:]?#]*)?$'
loopback_url='^http://(localhost|127[.]0[.]0[.]1|\[::1\])(:[0-9]{1,5})?(/[^[:space:]?#]*)?$'
if ! [[ $MESSAGEPIT_URL =~ $https_url || $MESSAGEPIT_URL =~ $http_url ]]; then
	echo "Invalid MESSAGEPIT_URL: use HTTP or HTTPS without userinfo, a query, or a fragment." >&2
	exit 2
fi
if [[ -n $token && $MESSAGEPIT_URL =~ $http_url && ! $MESSAGEPIT_URL =~ $loopback_url && $allow_insecure_http != 1 ]]; then
	echo "MESSAGEPIT_URL must use HTTPS or direct loopback HTTP with credentials; set MESSAGEPIT_ALLOW_INSECURE_HTTP=1 for remote HTTP." >&2
	exit 2
fi
if ! command -v curl >/dev/null || ! command -v jq >/dev/null; then
	echo "curl and jq are required." >&2
	exit 2
fi

base="${MESSAGEPIT_URL%/}/api/v1/environments/${MESSAGEPIT_ENVIRONMENT_ID}"
url="${base}/correlations/${MESSAGEPIT_CORRELATION_ID}"
SECONDS=0
# Allow at most ten extra seconds for the final set of network requests.
request_deadline=$((max_wait + 10))
curl_proxy_options=()
if [[ $MESSAGEPIT_URL =~ $loopback_url ]]; then
	curl_proxy_options+=(--noproxy '*')
	if [[ $MESSAGEPIT_URL =~ ^http://localhost(:([0-9]{1,5}))?(/|$) ]]; then
		curl_proxy_options+=(--resolve "localhost:${BASH_REMATCH[2]:-80}:127.0.0.1")
	fi
fi

# Pass any token through stdin so it does not appear in curl's process arguments.
# Responses are never printed, including on failure.
fetch() {
	local response remaining timeout method=${2:-GET}
	if [[ ${3:-} == cleanup ]]; then
		remaining=3
	else
		remaining=$((request_deadline - SECONDS))
	fi
	if (( remaining <= 0 )); then return 1; fi
	timeout=10
	if (( remaining < timeout )); then timeout=$remaining; fi
	if ! response=$({
		if [[ -n $token ]]; then printf 'header = "Authorization: Bearer %s"\n' "$token"; else printf '\n'; fi
	} |
		curl -q --config - --proto '=http,https' --silent --show-error --max-time "$timeout" --request "$method" \
			"${curl_proxy_options[@]}" --max-filesize 67108864 --write-out $'\n%{http_code}' --url "$1"); then
		return 1
	fi
	fetch_status=${response##*$'\n'}
	fetch_body=${response%$'\n'*}
}

# Absence requires an observation established before the first snapshot. The
# server records only channel flags in the same transaction as each capture.
observation_url="${url}/observations"

check_observation_body() {
	local unexpected
	if ! jq -es --arg id "$observation_id" '
		if length == 1 then .[0] else error("invalid response") end |
		type == "object" and .id == $id and
		(.expires_at | type == "number") and
		(.email | type == "boolean") and (.sms | type == "boolean") and
		(.webhooks | type == "boolean")
	' <<<"$fetch_body" >/dev/null 2>&1; then
		echo "Unable to query the MessagePit observation." >&2
		exit 1
	fi
	unexpected=$(jq -r --argjson emails "$no_emails" --argjson sms "$no_sms" --argjson webhooks "$no_webhooks" '
		[if $emails == 1 and .email then "email" else empty end,
		 if $sms == 1 and .sms then "sms" else empty end,
		 if $webhooks == 1 and .webhooks then "webhooks" else empty end] | join(" ")
	' <<<"$fetch_body")
	if [[ -n $unexpected ]]; then
		echo "Unexpected captures in forbidden channels: $unexpected" >&2
		report_kind=unexpected
		exit 1
	fi
}

check_observation() {
	if ! fetch "${observation_url}/${observation_id}" || [[ $fetch_status != 200 ]]; then
		echo "Unable to query the MessagePit observation." >&2
		exit 1
	fi
	check_observation_body
}

if (( forbidden_total > 0 )); then
	if ! fetch "$observation_url" POST || [[ $fetch_status != 201 ]]; then
		echo "Unable to start a reliable MessagePit absence observation." >&2
		exit 1
	fi
	observation_id=$(jq -ers '
		if length == 1 then .[0] else error("invalid response") end |
		if (type == "object" and (.id | type == "string" and test("^[A-Za-z0-9_-]{1,128}$"))) then .id else error("invalid response") end
	' <<<"$fetch_body" 2>/dev/null) || observation_id=''
	if [[ -z $observation_id ]]; then
		echo "Unable to start a reliable MessagePit absence observation." >&2
		exit 1
	fi
	check_observation_body
	SECONDS=0
	request_deadline=$((max_wait + 10))
fi

# Read ID-only pages within the request deadline and a bounded duplicate set.
# Old servers omit next_cursor; a full legacy response may be incomplete.
readonly scan_tracking_budget=8388608
load_index() {
	local cursor='' next='' page_url page_data page_count page_number=0 has_cursor records
	local seen_cursors='|' seen_bytes=0 encoded_id seen_var kind id minimum matched filtered filter jq_status label
	found_email=0
	found_sms=0
	found_webhooks=0
	index_incomplete=false
	while true; do
		((page_number += 1))
		page_url="${url}?limit=100"
		if [[ -n $cursor ]]; then page_url+="&cursor=$cursor"; fi
		if ! fetch "$page_url"; then
			if (( SECONDS >= request_deadline )); then index_incomplete=true; return 0; fi
			return 1
		fi
		if [[ $fetch_status != 200 ]]; then return 1; fi
		if ! page_data=$(jq -ers '
			if length == 1 then .[0] else error("invalid response") end |
			if (type == "object" and
				(.records | type == "array" and length <= 100 and
					all(.[]; type == "object" and
						(.kind == "messages" or .kind == "sms" or .kind == "webhooks") and
						(.id | type == "string" and test("^[A-Za-z0-9_-]{1,128}$")))) and
				(if has("next_cursor") then
					(.next_cursor | if type == "string" then test("^[A-Za-z0-9_-]{0,256}$") else false end)
				else true end)) then
				(if has("next_cursor") then "true" else "false" end),
				(.records | length | tostring),
				("cursor:" + (.next_cursor // "")),
				(.records[] | "\(.kind):\(.id)")
			else error("invalid response") end
		' <<<"$fetch_body" 2>/dev/null); then return 1; fi
		has_cursor=${page_data%%$'\n'*}
		page_data=${page_data#*$'\n'}
		page_count=${page_data%%$'\n'*}
		page_data=${page_data#*$'\n'}
		if [[ $page_data == *$'\n'* ]]; then
			next=${page_data%%$'\n'*}
			records=${page_data#*$'\n'}
		else
			next=$page_data
			records=''
		fi
		next=${next#cursor:}
		if [[ $has_cursor == false && $page_number -gt 1 ]] ||
			[[ -n $next && ( $page_count -ne 100 || $next == "$cursor" ) ]]; then return 1; fi
		if [[ -n $next ]]; then
			case $seen_cursors in *"|$next|"*) return 1 ;; esac
			if (( seen_bytes + ${#seen_cursors} + ${#next} + 1 > scan_tracking_budget )); then index_incomplete=true; return 0; fi
			seen_cursors+="${next}|"
		fi
		if [[ -n $records ]]; then
			while IFS=: read -r kind id; do
				if (( SECONDS >= request_deadline )); then index_incomplete=true; return 0; fi
				# Bash 3 has no associative arrays. These local variable names encode
				# validated IDs without collisions and disappear when the scan ends.
				encoded_id=${id//_/_u}
				encoded_id=${encoded_id//-/_d}
				seen_var="mim_assert_seen_$$_${kind}_${encoded_id}"
				if [[ ${!seen_var-} == 1 ]]; then return 1; fi
				if (( seen_bytes + ${#seen_cursors} + ${#seen_var} + 1 > scan_tracking_budget )); then index_incomplete=true; return 0; fi
				((seen_bytes += ${#seen_var} + 1))
				local "$seen_var=1"
				case $kind in
					messages) label=email; minimum=$expected_email; matched=$found_email; filtered=$email_filtered; filter=$email_filter ;;
					sms) label=sms; minimum=$expected_sms; matched=$found_sms; filtered=$sms_filtered; filter=$sms_filter ;;
					webhooks) label=webhooks; minimum=$expected_webhooks; matched=$found_webhooks; filtered=$webhook_filtered; filter=$webhook_filter ;;
				esac
				if [[ ( $kind == messages && $no_emails == 1 ) || ( $kind == sms && $no_sms == 1 ) || ( $kind == webhooks && $no_webhooks == 1 ) ]]; then
					echo "Unexpected captures in forbidden channels: $label" >&2
					report_kind=unexpected
					exit 1
				fi
				if (( matched >= minimum )); then continue; fi
				if [[ $filtered == true ]]; then
					if ! fetch "$base/$kind/$id"; then
						if (( SECONDS >= request_deadline )); then index_incomplete=true; return 0; fi
						return 2
					fi
					case $fetch_status in
						200)
							# IDs have already been restricted to ASCII letters, digits, _ and -;
							# provide the expected ID on stdin rather than in process arguments.
							if jq -es '
								if length == 2 and (.[0] | type == "string") and
									(.[1] | type == "object") and .[1].ID == .[0]
								then .[1] else error("invalid response") end |
							'"$filter" <<<"\"$id\""$'\n'"$fetch_body" >/dev/null 2>&1; then
								:
							else
								jq_status=$?
								if (( jq_status != 1 )); then return 2; fi
								continue
							fi ;;
						404) continue ;; # Retention or deletion can remove a capture.
						*) return 2 ;;
					esac
				fi
				case $kind in
					messages) ((found_email += 1)) ;;
					sms) ((found_sms += 1)) ;;
					webhooks) ((found_webhooks += 1)) ;;
				esac
			done <<<"$records"
		fi
		if (( forbidden_total == 0 && found_email >= expected_email && found_sms >= expected_sms && found_webhooks >= expected_webhooks )); then
			return 0
		fi
		if [[ $has_cursor == false ]]; then
			if (( page_count >= 100 )); then index_incomplete=true; fi
			return 0
		fi
		if [[ -z $next ]]; then return 0; fi
		cursor=$next
	done
}

# jq expands its own variables; Bash must leave them unchanged.
# shellcheck disable=SC2016
email_filter='
	(env.MESSAGEPIT_EXPECT_EMAIL_SUBJECT // "") as $subject |
	(env.MESSAGEPIT_EXPECT_EMAIL_BODY // "") as $body |
	(env.MESSAGEPIT_EXPECT_EMAIL_TO // "" | ascii_downcase) as $to |
	($subject == "" or ((.Subject // "") | contains($subject))) and
	($body == "" or ([.Text // "", .HTML // ""] | any(.[]; contains($body)))) and
	($to == "" or ((.To // []) | any(.[]; ((.Address // "") | ascii_downcase) == $to)))
'
# shellcheck disable=SC2016
sms_filter='
	(env.MESSAGEPIT_EXPECT_SMS_BODY // "") as $body |
	(env.MESSAGEPIT_EXPECT_SMS_TO // "") as $to |
	($body == "" or ((.Body // "") | contains($body))) and
	($to == "" or (.To // "") == $to)
'
# shellcheck disable=SC2016
webhook_filter='
	(env.MESSAGEPIT_EXPECT_WEBHOOK_METHOD // "" | ascii_upcase) as $method |
	(env.MESSAGEPIT_EXPECT_WEBHOOK_PATH // "") as $path |
	(env.MESSAGEPIT_EXPECT_WEBHOOK_BODY // "") as $body |
	($method == "" or ((.Method // "") | ascii_upcase) == $method) and
	($path == "" or (.Path // "") == $path) and
	($body == "" or ((.Body // "") | contains($body)))
'

while true; do
	# For an absence check, take the final snapshot only after the full window.
	window_ended=false
	if (( SECONDS >= max_wait )); then window_ended=true; fi
	if (( forbidden_total > 0 )); then check_observation; fi
	if load_index; then
		:
	else
		result=$?
		if (( result == 2 )); then
			echo "Unable to inspect a MessagePit capture." >&2
		else
			echo "Unable to query the MessagePit environment." >&2
		fi
		exit 1
	fi
	if (( SECONDS >= max_wait )); then window_ended=true; fi
	all_matched=true
	unmatched_channels=()
	if (( found_email < expected_email )); then all_matched=false; unmatched_channels+=(email); fi
	if (( found_sms < expected_sms )); then all_matched=false; unmatched_channels+=(sms); fi
	if (( found_webhooks < expected_webhooks )); then all_matched=false; unmatched_channels+=(webhooks); fi
	if [[ $all_matched == true ]] && { (( forbidden_total == 0 )) || [[ $window_ended == true ]]; }; then
		if (( forbidden_total > 0 )); then
			check_observation
			exit 0
		fi
		exit 0
	fi
	if [[ $window_ended == true ]]; then
		if [[ $index_incomplete == true ]]; then
			echo "Cannot complete the MessagePit correlation scan within its budget or with this server." >&2
			exit 1
		fi
		echo "Timed out waiting for the expected MessagePit captures." >&2
		echo "Unmatched channels: ${unmatched_channels[*]}" >&2
		report_kind=timeout
		exit 1
	fi
	sleep 1
done
