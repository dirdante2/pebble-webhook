// pebble-webhook: nimmt Sprachaufnahmen des Pebble Index 01 an, transkribiert sie,
// erstellt Diktate oder Planungen mit Recherche und schiebt fertige Ergebnisse nach Joplin.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"pebble-webhook/internal/agent"
	"pebble-webhook/internal/app"
	"pebble-webhook/internal/config"
	"pebble-webhook/internal/joplin"
	"pebble-webhook/internal/store"
)

var version = "dev"

// Ziel, Pepper und öffentlicher Schlüssel des Empfängers der anonymen Statistik; kommen beim Build dazu
// (-ldflags -X), leer = Statistik aus.
var telemetrieURL, telemetriePepper, telemetrieKey string

const usage = `pebble-webhook <Befehl>

  serve     Dienst starten (Webhook, Verarbeitung, Web-App)
  agent     Agent für Aktionen aus der Web-App auf einem eigenen Server (Umgebung PEBBLE_AGENT_*, siehe ABLAUF.md)
  agent koppeln <adresse> <code> [env-datei]
            Agent mit dem Kurz-Code aus der Web-App (Benutzer → Agent) koppeln; schreibt ~/.config/pebble-agent/env
  agent-hook
            Freigabe-Hook des Agenten für claude (intern, liest stdin)
  enroll    Einmal-Link zur Passkey-Einrichtung ausgeben (15 Minuten gültig)
  zugang    Prüfzugang ohne Passkey anlegen: gibt ein Sitzungs-Cookie aus (Name als Argument);
            erscheint in der Web-App unter Geräte und lässt sich dort entfernen
  termine-nachtragen [Tage]
            fertige Notizen der letzten Tage (Standard 30) einmalig auf Termine prüfen
  notizen-einsortieren
            fertige Notizen ohne Liste einmalig in eine Liste legen (KI, sonst „Unsortiert“)
  gedaechtnis-roh [vorschlaege]
            rohe Korrektur-/Rückfrage-Zeilen im aktiven Gedächtnis (bzw. alle offenen Vorschläge) zu Beobachtungen machen
  gedaechtnis-zuruecksetzen
            alle Gedächtnis-Einträge samt Entscheidungen löschen (Beobachtungen bleiben); danach in der Web-App „Jetzt lernen“
  ersteinrichtung
            Hinweis zur Einrichtung ausgeben (Adresse öffnen, „Setup“/„Einrichten“ in den ersten 5 Minuten nach dem Start)
  aufnahmen-verschluesseln
            Aufnahmen bis 2.x sofort verschlüsselt in den Ordner des Nutzers legen (sonst 24 h nach dem Umzug)
  nutzer-anlegen <Name> [admin]
            Nutzer anlegen (Schlüssel, verschlüsselte Daten); danach mit PEBBLE_NUTZER=<Id> enroll den Passkey-Link
  schluessel-wiederherstellen <Nutzer-Id> <Code>
            Schlüsseldatei eines Nutzers mit seinem Wiederherstellungscode neu schreiben (Restore auf neuer Maschine)
  vorbereiten
            Datenbestand bei gestopptem Dienst auf den Stand dieses Programms bringen (vom Installer vor dem Start
            aufgerufen, ohne Zeitgrenze der Gesundheitsprüfung); --kann: nur prüfen, ob es den Befehl gibt
  adresse <https://name.domain>
            Öffentliche Adresse setzen (bei gestopptem Dienst, z. B. nach Umzug auf eine neue Domain); danach legen alle
            Nutzer neue Passkeys an; --kann: nur prüfen, ob es den Befehl gibt
  geheimnisse-versiegeln <system.db>
            API-Schlüssel und Web-Push-Schlüssel in einer Kopie von system.db (Backup) mit dem Systemschlüssel
            verschlüsseln (vom Installer für Update-Backups); --kann: nur prüfen, ob es den Befehl gibt
  verzeichnisse
            Ordner (DATA_DIR, DATA_DIR/users, MEDIA_DIR, BACKUP_DIR, KEY_DIR) anlegen und Besitzer/Rechte richten
            (als root; vor jedem Start durch systemd und beim Installieren); ohne root nur prüfen
  wiederherstellen [Backup]
            nur im Docker-Container: ohne Argument die Backups auflisten, sonst das Backup aus BACKUP_DIR zum Einspielen
            beim nächsten Start vormerken (danach Container neu starten; geht auch, wenn die App nicht mehr startet)
  healthcheck
            /healthz des laufenden Dienstes abfragen (Exit 0 = antwortet; HEALTHCHECK im Docker-Image)
  version   Version ausgeben
  schema [DATEI]
            Schema-Stand ausgeben, den dieses Programm kennt – mit DATEI den einer Datenbank (für den Installer)

Befehle für die Daten eines Nutzers (enroll, zugang, termine-nachtragen, notizen-einsortieren, gedaechtnis-…)
gelten für Nutzer 1, mit PEBBLE_NUTZER=<Id> für einen anderen.

Start-Werte (LISTEN, DATA_DIR, MEDIA_DIR, BACKUP_DIR, KEY_DIR) kommen aus der Umgebung; außerhalb von systemd wird die
Datei aus PEBBLE_ENV_FILE gelesen (Standard /etc/pebble-webhook/env). Alle übrigen Einstellungen
liegen in der Datenbank und werden in der Web-App gepflegt.`

func main() {
	log.SetFlags(0)      // Zeitstempel setzt das Journal
	syscall.Umask(0o027) // Datenbanken, Schlüssel und Aufnahmen nie für andere lesbar (auch beim Aufruf über die Kommandozeile)
	cmd := ""
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	switch cmd {
	case "agent":
		if len(os.Args) > 2 && os.Args[2] == "koppeln" {
			if len(os.Args) < 5 {
				fmt.Fprintln(os.Stderr, "pebble-webhook agent koppeln <adresse> <code> [env-datei]")
				os.Exit(2)
			}
			env := agent.DefaultEnvFile()
			if len(os.Args) > 5 {
				env = os.Args[5]
			}
			fail(agent.Pair(os.Args[3], os.Args[4], env))
			return
		}
		fail(runAgent())
		return
	case "agent-hook":
		agent.RunHook(os.Stdin, os.Stdout)
		return
	}
	fail(dockerUser(cmd == "serve" || cmd == "verzeichnisse"))
	switch cmd {
	case "serve":
		fail(serve())
	case "enroll":
		fail(enroll())
	case "zugang":
		fail(access())
	case "termine-nachtragen":
		fail(backfill())
	case "notizen-einsortieren":
		fail(sortNotes())
	case "gedaechtnis-roh":
		fail(rawMemory())
	case "gedaechtnis-zuruecksetzen":
		fail(resetMemory())
	case "ersteinrichtung":
		fail(setupLink())
	case "aufnahmen-verschluesseln":
		fail(sealAudio())
	case "nutzer-anlegen":
		fail(addUser())
	case "schluessel-wiederherstellen":
		fail(recoverKey())
	case "vorbereiten":
		if len(os.Args) > 2 && os.Args[2] == "--kann" {
			fmt.Println("ja")
			return
		}
		fail(prepare())
	case "verzeichnisse":
		if len(os.Args) > 2 && os.Args[2] == "--kann" {
			fmt.Println("ja")
			return
		}
		fail(dirs())
	case "adresse":
		if len(os.Args) > 2 && os.Args[2] == "--kann" {
			fmt.Println("ja")
			return
		}
		if len(os.Args) < 3 {
			fail(errors.New("Aufruf: adresse https://name.domain"))
		}
		boot, err := loadBoot()
		fail(err)
		fail(app.SetPublicURL(boot.DataDir, os.Args[2]))
	case "geheimnisse-versiegeln":
		if len(os.Args) > 2 && os.Args[2] == "--kann" {
			fmt.Println("ja")
			return
		}
		if len(os.Args) < 3 {
			fail(errors.New("Aufruf: geheimnisse-versiegeln <system.db>"))
		}
		boot, err := loadBoot()
		fail(err)
		fail(app.SealSystemSecrets(os.Args[2], boot.KeyDir))
	case "healthcheck":
		fail(healthcheck())
	case "wiederherstellen":
		fail(restore())
	case "version":
		fmt.Println(version)
	case "schema":
		if len(os.Args) > 2 {
			v, err := store.DBSchema(os.Args[2])
			fail(err)
			fmt.Println(v)
		} else {
			fmt.Println(store.SchemaVersion)
		}
	default:
		fmt.Fprintln(os.Stderr, usage)
		os.Exit(2)
	}
}

// runAgent: Agent-Daemon bis SIGTERM/SIGINT.
func runAgent() error {
	cfg, err := agent.ConfigFromEnv()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	return agent.New(cfg).Run(ctx)
}

func fail(err error) {
	if err != nil {
		log.Fatalf("Fehler: %v", err)
	}
}

// loadBoot liest die Start-Werte aus der env-Datei (PEBBLE_ENV_FILE, sonst /etc/pebble-webhook/env) und der Umgebung.
func loadBoot() (config.Bootstrap, error) {
	envFile := os.Getenv("PEBBLE_ENV_FILE")
	if envFile == "" {
		envFile = "/etc/pebble-webhook/env"
	}
	if err := config.LoadFile(envFile); err != nil && !errors.Is(err, os.ErrNotExist) {
		return config.Bootstrap{}, fmt.Errorf("%s: %w", envFile, err)
	}
	config.PrepareDockerKeys(log.Printf)
	return config.LoadBootstrap(), nil
}

// healthcheck fragt /healthz des laufenden Dienstes ab (Docker-Image ohne Shell und curl).
func healthcheck() error {
	boot, err := loadBoot()
	if err != nil {
		return err
	}
	c := http.Client{Timeout: 3 * time.Second}
	resp, err := c.Get("http://127.0.0.1:" + port(boot.Listen) + "/healthz")
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("/healthz antwortet %d", resp.StatusCode)
	}
	return nil
}

// dockerUser: das Docker-Image startet als root. Dann bekommen die Ordner Besitzer PUID:PGID (Vorgabe 1000:1000, wie der
// erste Nutzer der meisten Linux-Systeme – so passen eingebundene Host-Ordner), danach gibt der Prozess root ab.
// Gilt für jeden Befehl, auch per docker exec, damit nie Dateien root gehören. Ordner richten nur serve/verzeichnisse.
// Mit docker run --user läuft der Prozess gar nicht als root; dann prüft der Start nur, ob alles schreibbar ist.
func dockerUser(fixDirs bool) error {
	if !config.InDocker() || os.Geteuid() != 0 {
		return nil
	}
	id := func(k string) (int, error) {
		v := strings.TrimSpace(os.Getenv(k))
		if v == "" {
			return 1000, nil
		}
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			return 0, fmt.Errorf("%s=%q ist keine Nutzer- bzw. Gruppen-Id", k, v)
		}
		return n, nil
	}
	uid, err := id("PUID")
	if err != nil {
		return err
	}
	gid, err := id("PGID")
	if err != nil {
		return err
	}
	if fixDirs {
		boot, err := loadBoot()
		if err != nil {
			return err
		}
		// Der Ordner der env-Datei (/config) selbst: muss durchsuchbar sein, auch wenn er vom Host eingebunden ist.
		if dir := filepath.Dir(os.Getenv("PEBBLE_ENV_FILE")); dir != "/" && dir != "." {
			if err := os.MkdirAll(dir, 0o750); err == nil {
				os.Lchown(dir, uid, gid)
				os.Lchown(os.Getenv("PEBBLE_ENV_FILE"), uid, gid)
			}
		}
		report, err := config.EnsureDirsFor(boot, uid, gid)
		for _, r := range report {
			log.Printf("Ordner: %s", r)
		}
		if err != nil {
			return err
		}
	}
	if uid == 0 {
		return nil // ausdrücklich PUID=0: bleibt root
	}
	if err := syscall.Setgroups(nil); err != nil {
		return fmt.Errorf("Gruppen abgeben: %w", err)
	}
	if err := syscall.Setgid(gid); err != nil {
		return fmt.Errorf("Gruppe %d: %w", gid, err)
	}
	if err := syscall.Setuid(uid); err != nil {
		return fmt.Errorf("Nutzer %d: %w", uid, err)
	}
	return nil
}

// restore: Docker-Notfallweg zum Wiederherstellen ohne Web-App (z. B. zurück auf ein älteres Image).
func restore() error {
	if !config.InDocker() {
		return fmt.Errorf("nur im Docker-Container – sonst in der Web-App oder mit install.sh wiederherstellen")
	}
	boot, err := loadBoot()
	if err != nil {
		return err
	}
	if len(os.Args) < 3 {
		list := app.BackupList(boot)
		if len(list) == 0 {
			fmt.Println("Keine Backups in", boot.BackupDir)
			return nil
		}
		fmt.Println("Backups in", boot.BackupDir, "(neueste zuerst):")
		for _, l := range list {
			fmt.Println("  " + l)
		}
		return nil
	}
	if err := app.RequestRestore(boot, os.Args[2]); err != nil {
		return err
	}
	fmt.Println("Vorgemerkt – Container neu starten (docker compose up -d bzw. docker restart <name>); der Start spielt das Backup ein und sichert vorher den jetzigen Stand.")
	return nil
}

// dirs richtet als root die Ordner ein (Mounts nach Anlegen oder Wiederherstellen gehören oft root); sonst nur Prüfung.
func dirs() error {
	boot, err := loadBoot()
	if err != nil {
		return err
	}
	if os.Geteuid() != 0 {
		if err := config.CheckDirs(boot); err != nil {
			return err
		}
		fmt.Println("Ordner in Ordnung")
		return nil
	}
	report, err := config.EnsureDirs(boot)
	for _, r := range report {
		log.Printf("Ordner: %s", r)
	}
	return err
}

// openDB liest die Start-Werte, bringt den Datenbestand auf den Stand dieses Programms (Umzug von pebble.db bis 2.x)
// und öffnet system.db.
func openDB() (config.Bootstrap, *store.System, error) {
	boot, err := loadBoot()
	if err != nil {
		return boot, nil, err
	}
	// Alle Ordner da und beschreibbar? Sonst klar abbrechen statt mitten im Betrieb (z. B. Mount gehört root).
	if err := config.CheckDirs(boot); err != nil {
		return boot, nil, err
	}
	if err := app.Prepare(boot); err != nil {
		return boot, nil, err
	}
	db, err := store.OpenSystem(filepath.Join(boot.DataDir, "system.db"))
	return boot, db, err
}

// setup baut das System und öffnet die Daten aller Nutzer.
func setup() (*app.System, error) {
	boot, db, err := openDB()
	if err != nil {
		return nil, err
	}
	cfg, err := app.LoadSettings(db, boot)
	if err != nil {
		db.Close()
		if errors.Is(err, app.ErrNotConfigured) {
			return nil, fmt.Errorf("not configured yet – setup wizard: pebble ersteinrichtung")
		}
		return nil, err
	}
	notes := func(c *config.Config) app.Notes {
		if c.JoplinURL == "" {
			return nil
		}
		return joplin.New(c.JoplinURL, c.JoplinEmail, c.JoplinPassword)
	}
	app.TelemetryURL, app.TelemetryPepper, app.TelemetryKey = strings.TrimRight(telemetrieURL, "/"), telemetriePepper, telemetrieKey
	sys, err := app.NewSystem(cfg, db, app.NewAI(cfg.AI, db), version, notes)
	if err != nil {
		db.Close()
		return nil, err
	}
	if err := sys.OpenUsers(); err != nil {
		db.Close()
		return nil, err
	}
	return sys, nil
}

// userID: Nutzer für Befehle der Kommandozeile (Umgebung PEBBLE_NUTZER, sonst 1).
func userID() int64 {
	if v, err := strconv.ParseInt(os.Getenv("PEBBLE_NUTZER"), 10, 64); err == nil && v > 0 {
		return v
	}
	return 1
}

// userApp: System samt geöffneter App des Nutzers aus userID.
func userApp() (*app.System, *app.App, error) {
	sys, err := setup()
	if err != nil {
		return nil, nil, err
	}
	a := sys.AppOf(userID())
	if a == nil {
		closeAll(sys)
		return nil, nil, fmt.Errorf("Daten von Nutzer %d nicht geöffnet (gesperrt oder Schlüssel fehlt)", userID())
	}
	return sys, a, nil
}

func closeAll(sys *app.System) {
	sys.Close()
	sys.DB.Close()
}

func serve() error {
	if config.InDocker() {
		boot, err := loadBoot()
		if err != nil {
			return err
		}
		if err := config.CheckDirs(boot); err != nil {
			return err
		}
		// Vorgemerktes Wiederherstellen, Backup vor einer neuen Version – vor dem Öffnen und Migrieren der Daten.
		if err := app.DockerStart(boot, version); err != nil {
			return err
		}
	}
	boot, db, err := openDB()
	if err != nil {
		return err
	}
	if _, err := app.LoadSettings(db, boot); err != nil {
		// Ohne gültige Einstellungen läuft nur der Einrichtungsassistent.
		return serveSetup(boot, db, err)
	}
	db.Close()
	a, err := setup()
	if err != nil {
		return err
	}
	defer closeAll(a)
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	done := make(chan struct{})
	go func() { a.Run(ctx); close(done) }()

	srv := &http.Server{Addr: a.Cfg.Listen, Handler: a.Handler(), ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout: 2 * time.Minute, IdleTimeout: 2 * time.Minute}
	errc := make(chan error, 1)
	go func() { errc <- srv.ListenAndServe() }()
	log.Printf("pebble-webhook %s hört auf %s", version, a.Cfg.Listen)

	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	shut, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	srv.Shutdown(shut)
	select {
	case <-done:
	case <-time.After(20 * time.Second):
	}
	return nil
}

func serveSetup(boot config.Bootstrap, db *store.System, loadErr error) error {
	defer db.Close()
	code, err := app.SetupCode(db)
	if err != nil {
		return err
	}
	users, _ := db.Users()
	if len(users) > 0 || !errors.Is(loadErr, app.ErrNotConfigured) {
		// Benutzte Installation mit ungültigen Einstellungen: kein „Einrichten“, nur der Link mit Code (Log, pebble ersteinrichtung).
		log.Printf("Setup wizard: http://<server>:%s/ersteinrichtung?code=%s", port(boot.Listen), code)
	}
	if errors.Is(loadErr, app.ErrNotConfigured) {
		log.Printf("pebble-webhook %s: not configured yet", version)
	} else {
		log.Printf("pebble-webhook %s: invalid settings (%v) – correct them in the setup wizard", version, loadErr)
	}
	if len(users) == 0 && errors.Is(loadErr, app.ErrNotConfigured) {
		log.Printf("Setup: open http://<server>:%s in a browser and choose \"Setup\" (German: \"Einrichten\") – only within 5 minutes after the start", port(boot.Listen))
	}
	s := &app.SetupServer{DB: db, Boot: boot, Version: version, LoadErr: loadErr}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	srv := &http.Server{Addr: boot.Listen, Handler: s.Handler(), ReadHeaderTimeout: 10 * time.Second}
	errc := make(chan error, 1)
	go func() { errc <- srv.ListenAndServe() }()
	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	shut, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return srv.Shutdown(shut)
}

func port(listen string) string {
	if i := strings.LastIndex(listen, ":"); i >= 0 {
		return listen[i+1:]
	}
	return listen
}

// prepare: Datenbank öffnen (prüft sie und führt alle Migrationsschritte aus) und wieder schließen.
func prepare() error {
	_, db, err := openDB()
	if err != nil {
		return err
	}
	return db.Close()
}

func sealAudio() error {
	sys, a, err := userApp()
	if err != nil {
		return err
	}
	defer closeAll(sys)
	n, err := a.SealLegacyAudio()
	fmt.Printf("Verschlüsselt und verschoben: %d Aufnahmen\n", n)
	return err
}

func addUser() error {
	if len(os.Args) < 3 || strings.TrimSpace(os.Args[2]) == "" {
		return fmt.Errorf("Aufruf: nutzer-anlegen <Name> [admin]")
	}
	role := store.RoleUser
	if len(os.Args) > 3 && os.Args[3] == "admin" {
		role = store.RoleAdmin
	}
	sys, err := setup()
	if err != nil {
		return err
	}
	defer closeAll(sys)
	a, _, err := sys.NewUser(strings.TrimSpace(os.Args[2]), role)
	if err != nil {
		return err
	}
	fmt.Printf("Nutzer %d angelegt (%s). Passkey-Link: PEBBLE_NUTZER=%d pebble enroll – den Wiederherstellungscode zeigt die Web-App nach der Anmeldung.\n", a.UserID, role, a.UserID)
	return nil
}

// recoverKey: Schlüsseldatei eines Nutzers mit seinem Wiederherstellungscode neu schreiben (z. B. nach Restore auf
// einer neuen Maschine; in der Web-App geht es nach der Anmeldung ebenso).
func recoverKey() error {
	if len(os.Args) < 4 {
		return fmt.Errorf("Aufruf: schluessel-wiederherstellen <Nutzer-Id> <Code>")
	}
	uid, err := strconv.ParseInt(os.Args[2], 10, 64)
	if err != nil {
		return fmt.Errorf("Nutzer-Id: Zahl erwartet")
	}
	boot, db, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()
	return app.RecoverKey(db, boot.KeyDir, uid, os.Args[3])
}

func setupLink() error {
	boot, db, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()
	_, lerr := app.LoadSettings(db, boot)
	if lerr == nil {
		return fmt.Errorf("already configured – settings in the web app under Status → Settings")
	}
	if users, _ := db.Users(); len(users) > 0 || !errors.Is(lerr, app.ErrNotConfigured) {
		code, err := app.SetupCode(db)
		if err != nil {
			return err
		}
		fmt.Printf("Setup wizard (invalid settings; open in a browser):\n\n  http://<server>:%s/ersteinrichtung?code=%s\n", port(boot.Listen), code)
		return nil
	}
	fmt.Printf("Setup (open in a browser, choose \"Setup\" (German: \"Einrichten\"); only within 5 minutes after the service started):\n\n  http://<server>:%s\n\nToo late? Restart the service: systemctl restart pebble-webhook\n", port(boot.Listen))
	return nil
}

func access() error {
	name := "Prüfzugang"
	if len(os.Args) > 2 {
		name = os.Args[2]
	}
	sys, err := setup()
	if err != nil {
		return err
	}
	defer closeAll(sys)
	cookie, err := sys.TestAccess(userID(), name)
	if err != nil {
		return err
	}
	fmt.Println(cookie)
	return nil
}

func enroll() error {
	sys, err := setup()
	if err != nil {
		return err
	}
	defer closeAll(sys)
	link, err := sys.EnrollLink(userID())
	if err != nil {
		return err
	}
	fmt.Printf("Einmal-Link (15 Minuten gültig, nur einmal nutzbar):\n\n  %s\n\nIm Browser des Geräts öffnen, das den Passkey bekommen soll.\n", link)
	return nil
}

func backfill() error {
	days := 30
	if len(os.Args) > 2 {
		n, err := strconv.Atoi(os.Args[2])
		if err != nil || n < 1 {
			return fmt.Errorf("Tage: positive Zahl erwartet")
		}
		days = n
	}
	sys, a, err := userApp()
	if err != nil {
		return err
	}
	defer closeAll(sys)
	checked, found, cost, err := a.BackfillAppointments(context.Background(), days)
	fmt.Printf("Geprüft: %d, Termine erkannt: %d, Kosten: %.4f USD\n", checked, found, cost)
	return err
}

func sortNotes() error {
	sys, a, err := userApp()
	if err != nil {
		return err
	}
	defer closeAll(sys)
	checked, sorted, cost, err := a.BackfillNoteLists(context.Background())
	fmt.Printf("Ohne Liste: %d, einsortiert: %d, Kosten: %.4f USD\n", checked, sorted, cost)
	return err
}

func rawMemory() error {
	sys, a, err := userApp()
	if err != nil {
		return err
	}
	defer closeAll(sys)
	n, err := a.RawToObservations(len(os.Args) > 2 && os.Args[2] == "vorschlaege")
	fmt.Printf("Zu Beobachtungen gemacht: %d (die KI wertet sie in etwa 10 Minuten aus)\n", n)
	return err
}

func resetMemory() error {
	sys, a, err := userApp()
	if err != nil {
		return err
	}
	defer closeAll(sys)
	n, err := a.DB.ResetMemory()
	fmt.Printf("Gedächtnis zurückgesetzt: %d Einträge entfernt\n", n)
	return err
}
