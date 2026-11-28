package storage

import (
	"bytes"
	"embed"
	"log"
	"path"
	"sort"
	"strings"
	"text/template"

	"github.com/axllent/semver"
	"github.com/coreydaley/messagepit/internal/logger"
)

//go:embed schemas/*
var schemaScripts embed.FS

// Create tables and apply schemas if required
func dbApplySchemas() error {
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS ` + tenant("schemas") + ` (Version TEXT PRIMARY KEY NOT NULL)`); err != nil {
		return err
	}

	var legacyMigrationTable int
	err := db.QueryRow(`SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE type='table' AND name=?)`, tenant("darwin_migrations")).Scan(&legacyMigrationTable)
	if err != nil {
		return err
	}

	if legacyMigrationTable == 1 {
		rows, err := db.Query(`SELECT version FROM ` + tenant("darwin_migrations"))
		if err != nil {
			return err
		}

		legacySchemas := []string{}

		for rows.Next() {
			var oldID string
			if err := rows.Scan(&oldID); err == nil {
				legacySchemas = append(legacySchemas, semver.MajorMinor(oldID)+"."+semver.Patch(oldID))
			}
		}

		legacySchemas = semver.SortMin(legacySchemas)

		for _, v := range legacySchemas {
			var migrated int
			err := db.QueryRow(`SELECT EXISTS(SELECT 1 FROM `+tenant("schemas")+` WHERE Version = ?)`, v).Scan(&migrated)
			if err != nil {
				return err
			}
			if migrated == 0 {
				// copy to tenant("schemas")
				if _, err := db.Exec(`INSERT INTO `+tenant("schemas")+` (Version) VALUES (?)`, v); err != nil {
					return err
				}
			}
		}
	}

	schemaFiles, err := schemaScripts.ReadDir("schemas")
	if err != nil {
		log.Fatal(err)
	}

	temp := template.New("")
	temp.Funcs(
		template.FuncMap{
			"tenant": tenant,
		},
	)

	type schema struct {
		Name   string
		Semver string
	}

	scripts := []schema{}

	for _, s := range schemaFiles {
		if !s.Type().IsRegular() || !strings.HasSuffix(s.Name(), ".sql") {
			continue
		}

		schemaID := strings.TrimSuffix(s.Name(), ".sql")

		if !semver.IsValid(schemaID) {
			logger.Log().Warnf("[db] invalid schema name: %s", s.Name())
			continue
		}

		script := schema{s.Name(), semver.MajorMinor(schemaID) + "." + semver.Patch(schemaID)}
		scripts = append(scripts, script)
	}

	// sort schemas by semver, low to high
	sort.Slice(scripts, func(i, j int) bool {
		return semver.Compare(scripts[j].Semver, scripts[i].Semver) == 1
	})

	for _, s := range scripts {
		if sqlDriver == "rqlite" {
			// Shared mode requires transactional SQLite. These schemas are not
			// needed by the standalone rqlite workflow.
			switch s.Semver {
			case "4.0.0", "4.1.0", "4.2.0", "4.3.0", "4.4.0", "4.5.0", "4.6.0", "4.7.0", "4.8.0", "4.9.0", "4.10.0", "4.13.0", "4.14.0", "4.16.0", "4.18.0", "4.19.0", "4.21.0", "4.22.0", "4.23.0", "4.26.0", "4.27.0", "4.28.0", "4.29.0", "4.30.0", "4.31.0", "4.33.0", "4.35.0", "4.37.0", "4.38.0", "4.40.0", "4.41.0", "4.43.0", "4.46.0", "4.48.0", "4.49.0", "4.50.0", "4.51.0", "4.52.0", "4.54.0":
				continue
			}
		}
		var complete int
		err := db.QueryRow(`SELECT EXISTS(SELECT 1 FROM `+tenant("schemas")+` WHERE Version = ?)`, s.Semver).Scan(&complete)
		if err != nil {
			return err
		}

		if complete == 1 {
			// already completed, ignore
			continue
		}
		// use path.Join for Windows compatibility, see https://github.com/golang/go/issues/44305
		b, err := schemaScripts.ReadFile(path.Join("schemas", s.Name))
		if err != nil {
			return err
		}

		// parse import script
		t1, err := temp.Parse(string(b))
		if err != nil {
			return err
		}

		buf := new(bytes.Buffer)

		if err := t1.Execute(buf, nil); err != nil {
			return err
		}

		if err := applySchema(s.Semver, buf.String()); err != nil {
			return err
		}

		logger.Log().Debugf("[db] applied schema: %s", s.Name)
	}

	return nil
}

// applySchema commits shared-era SQLite migrations with their version marker.
// Older migrations retain their existing behavior because some change PRAGMAs
// that cannot take effect inside a transaction. Rqlite migrations 4.11, 4.12
// 4.15, 4.17, 4.20, 4.24, 4.25, 4.32, 4.34, 4.36, 4.39, 4.42, 4.44, 4.45
// 4.47 and 4.53 use its atomic batch API so changes and markers commit together.
func applySchema(version, script string) error {
	marker := `INSERT INTO ` + tenant("schemas") + ` (Version) VALUES (?)`
	if sqlDriver == "rqlite" && (version == "4.11.0" || version == "4.12.0" || version == "4.15.0" || version == "4.17.0" || version == "4.20.0" || version == "4.24.0" || version == "4.25.0" || version == "4.32.0" || version == "4.34.0" || version == "4.36.0" || version == "4.39.0" || version == "4.42.0" || version == "4.44.0" || version == "4.45.0" || version == "4.47.0" || version == "4.53.0") {
		return applyRqliteSchema(script, marker, version)
	}
	if sqlDriver != "sqlite" || semver.Compare(version, "4.0.0") < 0 {
		if _, err := db.Exec(script); err != nil {
			return err
		}
		_, err := db.Exec(marker, version)
		return err
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(script); err != nil {
		return err
	}
	if _, err := tx.Exec(marker, version); err != nil {
		return err
	}
	return tx.Commit()
}

// These functions are used to migrate data formats/structure on startup.
func dataMigrations() {
	// ensure DeletedSize has a value if empty
	if SettingGet("DeletedSize") == "" {
		_ = SettingPut("DeletedSize", "0")
	}
}
