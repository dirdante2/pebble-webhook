package config

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// DockerMarker: liegt nur im Docker-Image (vom Dockerfile geschrieben) und enthält den Image-Namen ohne Tag.
// Bewusst eine Datei statt einer Umgebungsvariable: im Container gilt der Docker-Modus immer, er lässt sich nicht abschalten.
const DockerMarker = "/etc/pebble-webhook-docker"

var docker = sync.OnceValues(func() (bool, string) {
	b, err := os.ReadFile(DockerMarker)
	if err != nil {
		return false, ""
	}
	return true, strings.TrimSpace(string(b))
})

// InDocker: läuft im Docker-Image (kein Updater, Updates nur per neuem Image).
func InDocker() bool { d, _ := docker(); return d }

// DockerImage: Image-Name ohne Tag (für den angezeigten docker-pull-Befehl), leer außerhalb von Docker.
func DockerImage() string { _, img := docker(); return img }

// Docker: Schlüssel liegen in einem eigenen Volume /keys, getrennt von Daten und Backups in /config (OWASP Key
// Management: Schlüssel nie neben den Daten, die sie schützen). Ältere Container hatten sie unter /config/keys.
const (
	DockerKeyDir    = "/keys"
	legacyKeyDir    = "/config/keys"
	mountInfoPath   = "/proc/self/mountinfo"
	anonVolumeChars = "0123456789abcdef"
)

var (
	keyDirOnce sync.Once
	keyDirWarn string
)

// KeyDirWarning: Hinweis für Admins, wenn die Schlüssel nicht in einem eigenen Volume liegen (leer = alles gut).
func KeyDirWarning() string { return keyDirWarn }

// PrepareDockerKeys (vor dem Lesen von KEY_DIR, einmal je Prozess): liegen Schlüssel noch unter /config/keys und ist
// /keys ein eigenes Volume, ziehen sie um (kopieren, gegenlesen, dann erst das Original löschen). Fehlt das Volume,
// bleibt alles, wo es ist, und die Statusseite warnt.
func PrepareDockerKeys(logf func(string, ...any)) {
	keyDirOnce.Do(func() {
		if !InDocker() || strings.TrimSpace(os.Getenv("KEY_DIR")) != DockerKeyDir {
			return
		}
		own := ownVolume(DockerKeyDir)
		old := keyFiles(legacyKeyDir)
		switch {
		case len(old) > 0 && !own:
			os.Setenv("KEY_DIR", legacyKeyDir)
			keyDirWarn = "Die Schlüssel liegen noch im Daten-Volume (/config/keys). Ein eigenes Volume für /keys einbinden (siehe compose.yaml) – beim nächsten Start ziehen sie selbst um."
		case len(old) > 0:
			if err := moveKeys(old, legacyKeyDir, DockerKeyDir); err != nil {
				os.Setenv("KEY_DIR", legacyKeyDir)
				keyDirWarn = "Schlüssel nicht umgezogen (" + err.Error() + "); sie bleiben vorerst unter /config/keys."
				logf("Schlüssel: Umzug nach %s fehlgeschlagen: %v", DockerKeyDir, err)
				return
			}
			logf("Schlüssel: %d Datei(en) von %s in das eigene Volume %s umgezogen", len(old), legacyKeyDir, DockerKeyDir)
		case !own:
			keyDirWarn = "/keys ist kein eigenes Volume – die Schlüssel gehen beim Neuanlegen des Containers verloren. Ein Volume für /keys einbinden (siehe compose.yaml)."
		}
	})
}

// ownVolume: der Ordner ist eingebunden (benanntes Volume oder Host-Ordner), kein anonymes Volume.
func ownVolume(dir string) bool {
	b, err := os.ReadFile(mountInfoPath)
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(b), "\n") {
		f := strings.Fields(line)
		if len(f) < 5 || f[4] != dir {
			continue
		}
		return !anonymousVolume(f[3])
	}
	return false
}

// anonymousVolume: Quelle …/volumes/<64 Hex-Zeichen>/_data – Docker hat das Volume ohne Namen angelegt.
func anonymousVolume(root string) bool {
	p := strings.Split(strings.TrimSuffix(root, "/"), "/")
	if len(p) < 3 || p[len(p)-1] != "_data" || p[len(p)-3] != "volumes" {
		return false
	}
	id := p[len(p)-2]
	return len(id) == 64 && strings.Trim(id, anonVolumeChars) == ""
}

func keyFiles(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if e.Type().IsRegular() {
			out = append(out, e.Name())
		}
	}
	return out
}

// moveKeys: erst alle kopieren und gegenlesen, dann die Originale löschen. Liegt im Ziel schon eine andere Datei
// gleichen Namens, wird nichts verschoben.
func moveKeys(names []string, from, dst string) error {
	for _, n := range names {
		src, err := os.ReadFile(filepath.Join(from, n))
		if err != nil {
			return err
		}
		p := filepath.Join(dst, n)
		if have, err := os.ReadFile(p); err == nil {
			if !bytes.Equal(have, src) {
				return fmt.Errorf("%s liegt in beiden Ordnern mit anderem Inhalt", n)
			}
			continue
		}
		if err := writeSynced(p, src); err != nil {
			return err
		}
		if have, err := os.ReadFile(p); err != nil || !bytes.Equal(have, src) {
			return fmt.Errorf("%s nach dem Kopieren nicht lesbar", n)
		}
	}
	for _, n := range names {
		os.Remove(filepath.Join(from, n))
	}
	return nil
}

func writeSynced(p string, b []byte) error {
	f, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(b); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}
