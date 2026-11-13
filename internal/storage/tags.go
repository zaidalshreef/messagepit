package storage

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"sync"

	"github.com/coreydaley/messagepit/config"
	"github.com/coreydaley/messagepit/internal/logger"
	"github.com/coreydaley/messagepit/internal/tools"
	"github.com/leporo/sqlf"
)

var (
	addressPlusRe = regexp.MustCompile(`(?U)^(.*){1,}\+(.*)@`)
	addTagMutex   sync.RWMutex
)

// SetMessageTags will set the tags for a given database ID, removing any not in the array
func SetMessageTags(id string, tags []string) ([]string, error) {
	scope, err := tagScopeForMessage(context.Background(), db, id)
	if err != nil {
		return nil, err
	}
	applyTags := []string{}
	for _, t := range tags {
		t = tools.CleanTag(t)
		if t != "" && config.ValidTagRegexp.MatchString(t) && !tools.InArray(t, applyTags) {
			applyTags = append(applyTags, t)
		}
	}

	tagNames := []string{}
	currentTags, err := getMessageTags(context.Background(), db, id)
	if err != nil {
		return nil, err
	}
	origTagCount := len(currentTags)

	for _, t := range applyTags {
		if t == "" || !config.ValidTagRegexp.MatchString(t) || tools.InArray(t, currentTags) {
			continue
		}

		name, err := addMessageTag(id, t, scope)
		if err != nil {
			return []string{}, err
		}

		tagNames = append(tagNames, name)
	}

	if origTagCount > 0 {
		currentTags, err = getMessageTags(context.Background(), db, id)
		if err != nil {
			return nil, err
		}

		for _, t := range currentTags {
			if !tools.InArray(t, applyTags) {
				if err := deleteMessageTag(id, t); err != nil {
					return []string{}, err
				}
			}
		}
	}

	d := struct {
		ID   string
		Tags []string
	}{ID: id, Tags: applyTags}

	broadcast("update", d)

	return tagNames, nil
}

// AddMessageTag adds a tag to a message
func addMessageTag(id, name, scope string) (string, error) {
	// prevent two identical tags being added at the same time
	addTagMutex.Lock()

	var tagID int
	var foundName sql.NullString

	q := sqlf.From(tenant("tags")).
		Select("ID").To(&tagID).
		Select("Name").To(&foundName).
		Where("EnvironmentID = ?", scope)
	if scope == "" {
		q.Where("Name = ?", name)
	} else {
		q.Where("EnvironmentID <> ''").Where("Name = ? COLLATE BINARY", name)
	}

	// if tag exists - add tag to message
	if err := q.QueryRowAndClose(context.TODO(), db); err == nil {
		addTagMutex.Unlock()
		// check message does not already have this tag
		var exists int

		if err := sqlf.From(tenant("message_tags")).
			Select("COUNT(ID)").To(&exists).
			Where("ID = ?", id).
			Where("TagID = ?", tagID).
			QueryRowAndClose(context.Background(), db); err != nil {
			return "", err
		}
		if exists > 0 {
			// already exists
			return foundName.String, nil
		}

		logger.Log().Debug("[tags] adding a message tag")

		_, err := sqlf.InsertInto(tenant("message_tags")).
			Set("ID", id).
			Set("TagID", tagID).
			ExecAndClose(context.TODO(), db)

		return foundName.String, err
	}

	// new tag, add to the database
	if _, err := sqlf.InsertInto(tenant("tags")).
		Set("Name", name).
		Set("EnvironmentID", scope).
		ExecAndClose(context.TODO(), db); err != nil {
		addTagMutex.Unlock()
		return name, err
	}

	addTagMutex.Unlock()

	// add tag to the message
	return addMessageTag(id, name, scope)
}

// DeleteMessageTag deletes a tag from a message
func deleteMessageTag(id, name string) error {
	if _, err := sqlf.DeleteFrom(tenant("message_tags")).
		Where(tenant("message_tags.ID")+" = ?", id).
		Where(tenant("message_tags.Key")+` IN (SELECT Key FROM `+tenant("message_tags")+` LEFT JOIN `+tenant("tags")+` ON TagID=`+tenant("tags.ID")+` WHERE Name = ? COLLATE BINARY)`, name).
		ExecAndClose(context.TODO(), db); err != nil {
		return err
	}

	return pruneUnusedTags()
}

// GetAllTags returns all used tags
func GetAllTags() []string {
	var tags = []string{}
	var name string

	if err := sqlf.
		Select(`DISTINCT Name`).
		From(tenant("tags")).To(&name).
		Where(`EnvironmentID = ''`).
		OrderBy("Name").
		QueryAndClose(context.TODO(), db, func(_ *sql.Rows) {
			tags = append(tags, name)
		}); err != nil {
		logger.Log().Errorf("[db] %s", err.Error())
	}

	return tags
}

// GetAllTagsCount returns all used tags with their total messages
func GetAllTagsCount() map[string]int64 {
	var tags = make(map[string]int64)
	var name string
	var total float64 // use float64 for rqlite compatibility

	if err := sqlf.
		Select(`Name`).To(&name).
		Select(`COUNT(`+tenant("message_tags.TagID")+`) as total`).To(&total).
		From(tenant("tags")).
		LeftJoin(tenant("message_tags"), tenant("tags.ID")+" = "+tenant("message_tags.TagID")).
		Where(tenant("tags.EnvironmentID")+` = ''`).
		GroupBy(tenant("message_tags.TagID")).
		OrderBy("Name").
		QueryAndClose(context.TODO(), db, func(_ *sql.Rows) {
			tags[name] = int64(total)
		}); err != nil {
		logger.Log().Errorf("[db] %s", err.Error())
	}

	return tags
}

// RenameTag renames a tag
func RenameTag(from, to string) error {
	to = tools.CleanTag(to)
	if to == "" || !config.ValidTagRegexp.MatchString(to) {
		return fmt.Errorf("invalid tag name: %s", to)
	}

	if from == to {
		return nil // ignore
	}

	var id, existsID int

	q := sqlf.From(tenant("tags")).
		Select(`ID`).To(&id).
		Where(`EnvironmentID = ''`).
		Where(`Name = ?`, from).
		Limit(1)
	err := q.QueryRowAndClose(context.Background(), db)
	if err != nil {
		return fmt.Errorf("tag not found: %s", from)
	}

	// check if another tag by this name already exists
	q = sqlf.From(tenant("tags")).
		Select("ID").To(&existsID).
		Where(`EnvironmentID = ''`).
		Where(`Name = ?`, to).
		Where(`ID != ?`, id).
		Limit(1)
	err = q.QueryRowAndClose(context.Background(), db)
	if err == nil || existsID != 0 {
		return fmt.Errorf("tag already exists: %s", to)
	}

	q = sqlf.Update(tenant("tags")).
		Set("Name", to).
		Where("ID = ?", id)
	_, err = q.ExecAndClose(context.Background(), db)

	return err
}

// DeleteTag deleted a tag and removed all references to the tag
func DeleteTag(tag string) error {
	var id int

	q := sqlf.From(tenant("tags")).
		Select(`ID`).To(&id).
		Where(`EnvironmentID = ''`).
		Where(`Name = ?`, tag).
		Limit(1)
	err := q.QueryRowAndClose(context.Background(), db)
	if err != nil {
		return fmt.Errorf("tag not found: %s", tag)
	}

	// delete all references
	q = sqlf.DeleteFrom(tenant("message_tags")).
		Where(`TagID = ?`, id)
	_, err = q.ExecAndClose(context.Background(), db)
	if err != nil {
		return fmt.Errorf("error deleting tag references: %s", err.Error())
	}

	// delete tag
	q = sqlf.DeleteFrom(tenant("tags")).
		Where(`ID = ?`, id)
	_, err = q.ExecAndClose(context.Background(), db)
	if err != nil {
		return fmt.Errorf("error deleting tag: %s", err.Error())
	}

	return nil
}

// PruneUnusedTags will delete all unused tags from the database
func pruneUnusedTags() error {
	return pruneUnusedTagsWith(db)
}

func pruneUnusedTagsWith(executor sqlf.Executor) error {
	q := sqlf.From(tenant("tags")).
		Select(tenant("tags.ID")+", "+tenant("tags.Name")+", COUNT("+tenant("message_tags.ID")+") as COUNT").
		LeftJoin(tenant("message_tags"), tenant("tags.ID")+" = "+tenant("message_tags.TagID")).
		GroupBy(tenant("tags.ID"))

	toDel := []int{}
	var scanErr error

	if err := q.QueryAndClose(context.TODO(), executor, func(row *sql.Rows) {
		if scanErr != nil {
			return
		}
		var n string
		var id int
		var c int

		if err := row.Scan(&id, &n, &c); err != nil {
			scanErr = err
			return
		}

		if c == 0 {
			logger.Log().Debug("[tags] deleting an unused tag")
			toDel = append(toDel, id)
		}
	}); err != nil {
		return err
	}
	if scanErr != nil {
		return scanErr
	}

	if len(toDel) > 0 {
		for _, id := range toDel {
			if _, err := sqlf.DeleteFrom(tenant("tags")).
				Where("ID = ?", id).
				ExecAndClose(context.TODO(), executor); err != nil {
				return err
			}
		}
	}

	return nil
}

// Find tags set via --tags in raw message, useful for matching all headers etc.
// This function is largely superseded by the database searching, however this
// includes literally everything and is kept for backwards compatibility.
// Returns a comma-separated string.
func findTagsInRawMessage(message *[]byte) []string {
	tags := []string{}
	if len(tagFilters) == 0 {
		return tags
	}

	str := bytes.ToLower(*message)
	for _, t := range tagFilters {
		if bytes.Contains(str, []byte(t.Match)) {
			tags = append(tags, t.Tags...)
		}
	}

	return tags
}

// Returns tags found in email plus addresses (eg: test+tagname@example.com)
func (d Metadata) tagsFromPlusAddresses() []string {
	tags := []string{}
	for _, c := range d.To {
		matches := addressPlusRe.FindAllStringSubmatch(c.Address, 1)
		if len(matches) == 1 {
			tags = append(tags, strings.Split(matches[0][2], "+")...)
		}
	}
	for _, c := range d.Cc {
		matches := addressPlusRe.FindAllStringSubmatch(c.Address, 1)
		if len(matches) == 1 {
			tags = append(tags, strings.Split(matches[0][2], "+")...)
		}
	}
	for _, c := range d.Bcc {
		matches := addressPlusRe.FindAllStringSubmatch(c.Address, 1)
		if len(matches) == 1 {
			tags = append(tags, strings.Split(matches[0][2], "+")...)
		}
	}
	matches := addressPlusRe.FindAllStringSubmatch(d.From.Address, 1)
	if len(matches) == 1 {
		tags = append(tags, strings.Split(matches[0][2], "+")...)
	}

	return tools.SetTagCasing(tags)
}

func tagScopeForMessage(ctx context.Context, reader sqlf.Executor, id string) (string, error) {
	if sqlDriver == "rqlite" {
		return "", nil
	}
	query := fmt.Sprintf(`SELECT COALESCE(NULLIF((SELECT EnvironmentID FROM %s WHERE Kind = 'email' AND RecordID = ?), ?), '')`, tenant("message_ownership"))
	var scope string
	if err := reader.QueryRowContext(ctx, query, id, LegacyEnvironmentID).Scan(&scope); err != nil {
		return "", err
	}
	return scope, nil
}

// getMessageTags returns no partial tag list when a lookup fails or crosses scope.
func getMessageTags(ctx context.Context, reader sqlf.Executor, id string) ([]string, error) {
	expected := `''`
	args := []any{id}
	if sqlDriver != "rqlite" {
		expected = fmt.Sprintf(`COALESCE(NULLIF((SELECT EnvironmentID FROM %s WHERE Kind = 'email' AND RecordID = m.ID), ?), '')`, tenant("message_ownership"))
		args = []any{LegacyEnvironmentID, id}
	}
	query := fmt.Sprintf(`SELECT t.Name, t.EnvironmentID, %s FROM %s AS m LEFT JOIN %s AS t ON t.ID = m.TagID WHERE m.ID = ? ORDER BY t.Name`, expected, tenant("message_tags"), tenant("tags"))
	rows, err := reader.QueryContext(ctx, query, args...)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, unreadableCapture("email tags")
	}
	defer rows.Close()
	tags := []string{}
	for rows.Next() {
		var name, scope, owner string
		if err := rows.Scan(&name, &scope, &owner); err != nil || scope != owner {
			return nil, unreadableCapture("email tags")
		}
		tags = append(tags, name)
	}
	if err := rows.Err(); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, unreadableCapture("email tags")
	}
	return tags, nil
}

// SortedUniqueTags will return a unique slice of normalised tags
func sortedUniqueTags(s []string) []string {
	tags := []string{}
	added := make(map[string]bool)

	if len(s) == 0 {
		return tags
	}

	for _, p := range s {
		w := tools.CleanTag(p)
		if w == "" {
			continue
		}
		lc := strings.ToLower(w)
		if _, exists := added[lc]; exists {
			continue
		}
		if config.ValidTagRegexp.MatchString(w) {
			added[lc] = true
			tags = append(tags, w)
		} else {
			logger.Log().Debugf("[tags] ignoring invalid tag: %s", w)
		}
	}

	sort.Strings(tags)

	return tags
}
