package storage

import "github.com/leporo/sqlf"

// Scoped capture page orders, available on every channel.
const (
	CaptureSortNewest   = "newest"
	CaptureSortOldest   = "oldest"
	CaptureSortLargest  = "largest"
	CaptureSortSmallest = "smallest"
)

// smsBodyLengthSQL counts characters, so Arabic and Latin messages compare by what a reader sees.
const smsBodyLengthSQL = "IFNULL(length(m.Body), 0)"

// captureSizeColumns is what "largest" and "smallest" order by on each channel.
var captureSizeColumns = map[string]string{
	"email":   "m.Size",
	"sms":     smsBodyLengthSQL,
	"webhook": "IFNULL(m.BodySize, 0)",
}

// ValidCaptureSort reports whether a channel supports the requested order.
// An empty sort selects newest first.
func ValidCaptureSort(kind, sort string) bool {
	switch sort {
	case "", CaptureSortNewest:
		return true
	case CaptureSortOldest, CaptureSortLargest, CaptureSortSmallest:
		return captureSizeColumns[kind] != ""
	}
	return false
}

func isDefaultCaptureSort(sort string) bool {
	return sort == "" || sort == CaptureSortNewest
}

// captureOrdering is the keyset a page is ordered and continued by.
// A non-empty size orders by that expression instead of the capture time.
type captureOrdering struct {
	size      string
	ascending bool
}

func orderingFor(kind, sort string) captureOrdering {
	switch sort {
	case CaptureSortOldest:
		return captureOrdering{ascending: true}
	case CaptureSortLargest:
		return captureOrdering{size: captureSizeColumns[kind]}
	case CaptureSortSmallest:
		return captureOrdering{size: captureSizeColumns[kind], ascending: true}
	}
	return captureOrdering{}
}

func (o captureOrdering) orderBy(scoped bool) string {
	direction := "DESC"
	if o.ascending {
		direction = "ASC"
	}
	if o.size != "" {
		return o.size + " " + direction + ", m.ID " + direction
	}
	if !scoped {
		return "m.Created " + direction
	}
	return "m.Created " + direction + ", m.ID " + direction
}

func (o captureOrdering) applyPosition(q *sqlf.Stmt, after *capturePosition) {
	if after == nil {
		return
	}
	comparison := "<"
	if o.ascending {
		comparison = ">"
	}
	if o.size != "" {
		q.Where(`(`+o.size+`, m.ID) `+comparison+` (?, ?)`, after.Key, after.ID)
		return
	}
	q.Where(`(m.Created, m.ID) `+comparison+` (?, ?)`, after.Created, after.ID)
}
