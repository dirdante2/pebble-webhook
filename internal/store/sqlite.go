package store

import (
	"database/sql"
	"encoding/hex"
	"fmt"
	"net/url"
	"os"
	"strings"

	"github.com/ncruces/go-sqlite3"
	"github.com/ncruces/go-sqlite3/driver"
	"github.com/ncruces/go-sqlite3/ext/fts5"
	_ "github.com/ncruces/go-sqlite3/vfs/adiantum"
)

// KeySize: Länge eines Datenbank-Schlüssels (Adiantum, seitenweise Verschlüsselung).
const KeySize = 32

// fileURI baut die URI einer Datenbankdatei; mit Schlüssel über die verschlüsselnde VFS „adiantum“.
// Der Schlüssel selbst steht nur im Ziel von VACUUM INTO in der URI, sonst setzt ihn openSQLite per PRAGMA.
func fileURI(path string, encrypted bool, params url.Values) string {
	if params == nil {
		params = url.Values{}
	}
	if encrypted {
		params.Set("vfs", "adiantum")
	}
	u := url.URL{Scheme: "file", OmitHost: true, Path: path, RawQuery: params.Encode()}
	return u.String()
}

// openSQLite öffnet eine Datenbankdatei: key nil = Klartext, sonst verschlüsselt (len KeySize).
// Pragmas (Schlüssel zuerst) und FTS5 je Verbindung im Init-Callback – Pragmas in der URI liefen vor dem Schlüssel.
func openSQLite(path string, key []byte, readonly bool) (*sql.DB, error) {
	if key != nil && len(key) != KeySize {
		return nil, fmt.Errorf("Datenbank-Schlüssel: %d statt %d Byte", len(key), KeySize)
	}
	params := url.Values{}
	if readonly {
		params.Set("mode", "ro")
	}
	// foreign_keys: im Treiber schon Vorgabe, hier ausdrücklich – jede Verbindung prüft die Fremdschlüssel (ab Stand 11).
	pragmas := "PRAGMA busy_timeout=10000; PRAGMA temp_store=memory; PRAGMA foreign_keys=ON;"
	if !readonly {
		pragmas += " PRAGMA journal_mode=WAL; PRAGMA synchronous=FULL;"
	} else {
		pragmas += " PRAGMA query_only=1;"
	}
	hexKey := hex.EncodeToString(key)
	db, err := driver.Open(fileURI(path, key != nil, params), func(c *sqlite3.Conn) error {
		if key != nil {
			if err := c.Exec("PRAGMA hexkey='" + hexKey + "'"); err != nil {
				return err
			}
		}
		if err := c.Exec(pragmas); err != nil {
			return err
		}
		return fts5.Register(c)
	})
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	return db, nil
}

// snapshotURI: Ziel für VACUUM INTO – ohne Schlüssel ausdrücklich Klartext (VFS „os“; die Datei erbt sonst die VFS
// der Quelle), mit Schlüssel verschlüsselt.
func snapshotURI(path string, key []byte) string {
	if key == nil {
		return fileURI(path, false, url.Values{"vfs": {"os"}})
	}
	return fileURI(path, true, url.Values{"hexkey": {hex.EncodeToString(key)}})
}

// OpenReadOnly öffnet eine Datenbankdatei nur lesend (Prüfung hochgeladener Backups, Schema-Abfrage).
func OpenReadOnly(path string, key []byte) (*sql.DB, error) {
	return openSQLite(path, key, true)
}

// SnapshotTo schreibt eine in sich stimmige Kopie der Datenbank nach path – mit key verschlüsselt, ohne als Klartext
// (für den Umzug der Datenbank bis 2.x in die verschlüsselte Datenbank des ersten Nutzers).
func (s *Store) SnapshotTo(path string, key []byte) error {
	_, err := s.DB.Exec(`VACUUM INTO ?`, snapshotURI(path, key))
	return err
}

// CheckKey: die Datenbankdatei öffnet sich mit key und ist in sich stimmig.
func CheckKey(path string, key []byte) error {
	db, err := openSQLite(path, key, false)
	if err != nil {
		return err
	}
	defer db.Close()
	return quickCheck(db)
}

// Rekey schreibt die mit oldKey verschlüsselte Datenbank src als mit newKey verschlüsselte Kopie nach dst (fsync).
// Ein noch nicht übernommenes WAL von src fließt mit ein; src selbst bleibt unverändert.
func Rekey(src string, oldKey []byte, dst string, newKey []byte) error {
	if len(newKey) != KeySize {
		return fmt.Errorf("Datenbank-Schlüssel: %d statt %d Byte", len(newKey), KeySize)
	}
	db, err := openSQLite(src, oldKey, false)
	if err != nil {
		return err
	}
	if err := quickCheck(db); err != nil {
		db.Close()
		return err
	}
	_, err = db.Exec(`VACUUM INTO ?`, snapshotURI(dst, newKey))
	if cerr := db.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	f, err := os.OpenFile(dst, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	err = f.Sync()
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return CheckKey(dst, newKey)
}

// SnapshotFile schreibt eine in sich stimmige Kopie der unverschlüsselten Datenbank src nach dst, ohne sie zu
// migrieren (Backup vor dem Start einer neuen Version im Docker-Container, Dienst läuft noch nicht).
func SnapshotFile(src, dst string) error {
	db, err := openSQLite(src, nil, false)
	if err != nil {
		return err
	}
	defer db.Close()
	_, err = db.Exec(`VACUUM INTO ?`, snapshotURI(dst, nil))
	return err
}

// Tombstone legt an path eine leere Datenbank mit Schema-Stand 1000 an: Programme bis 2.x weigern sich damit zu
// starten (statt still mit leerer Datenbank), der Installer lehnt den Wechsel zu ihnen ab.
func Tombstone(path, note string) error {
	db, err := openSQLite(path, nil, false)
	if err != nil {
		return err
	}
	defer db.Close()
	for _, q := range []string{`CREATE TABLE IF NOT EXISTS umgezogen (hinweis TEXT NOT NULL)`, `DELETE FROM umgezogen`,
		`INSERT INTO umgezogen VALUES (?)`, `PRAGMA user_version = 1000`, `PRAGMA journal_mode = DELETE`} {
		var args []any
		if strings.Contains(q, "?") {
			args = append(args, note)
		}
		if _, err := db.Exec(q, args...); err != nil {
			return err
		}
	}
	return nil
}

// IsTombstone: path ist der Platzhalter aus Tombstone (nicht die Datenbank bis 2.x).
func IsTombstone(path string) bool {
	db, err := OpenReadOnly(path, nil)
	if err != nil {
		return false
	}
	defer db.Close()
	var n int
	return db.QueryRow(`SELECT COUNT(*) FROM umgezogen`).Scan(&n) == nil
}
