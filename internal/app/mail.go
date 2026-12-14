package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/smtp"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
	_ "github.com/emersion/go-message/charset" // Zeichensätze (ISO-8859-1, Windows-1252 …) der Mails
	"github.com/emersion/go-message/mail"
	"golang.org/x/net/html"

	"pebble-webhook/internal/config"
	"pebble-webhook/internal/store"
)

// Mail-Eingang (4.9.0): je Nutzer ein eigenes IMAP-Postfach. Mails erlaubter Absender werden Notizen (Quelle „mail“);
// die Auswertung macht daraus eine Sendung (sendungen.go) oder eine gewöhnliche Notiz. Gelesen wird nur: keine
// Flags, kein Löschen, kein Verschieben. Ablauf: ABLAUF.md, Abschnitt Mail-Eingang.

const (
	mailKeyUIDValidity = "mail:uidvalidity"
	mailKeyLastUID     = "mail:uid"
	mailKeyState       = "mail:stand" // JSON mailState: letzter Abruf für die Anzeige
	mailMaxText        = 12000        // so viele Zeichen des Mailtexts gehen in die Notiz
	mailMaxPerRun      = 200          // so viele neue Nachrichten je Abruf (der Rest beim nächsten)
)

// mailState: Ergebnis des letzten Abrufs.
type mailState struct {
	At      int64  `json:"zeit"`
	New     int    `json:"neu"`
	Skipped int    `json:"uebersprungen"`
	Error   string `json:"fehler,omitempty"`
}

// mailDial baut die Verbindung (Tests setzen eine unverschlüsselte zum Testserver).
var mailDial = func(cfg *config.Config) (*imapclient.Client, error) {
	addr := net.JoinHostPort(cfg.MailHost, strconv.Itoa(cfg.MailPort))
	opts := &imapclient.Options{Dialer: &net.Dialer{Timeout: 30 * time.Second}}
	if cfg.MailPort == 993 {
		return imapclient.DialTLS(addr, opts)
	}
	return imapclient.DialStartTLS(addr, opts)
}

// mailConfigured: Postfach vollständig eingetragen.
func (a *App) mailConfigured() bool {
	return a.Cfg.MailHost != "" && a.Cfg.MailUser != "" && a.Cfg.MailPassword != ""
}

// mailSyncIfDue: Schritt der Worker-Schleife – liest das Postfach, wenn der Takt abgelaufen ist.
func (a *App) mailSyncIfDue(ctx context.Context) {
	if a.Cfg.ShipmentsOff || !a.mailConfigured() || a.Cfg.MailIntervalMins <= 0 {
		return
	}
	if st := a.mailLastState(); st.At > 0 && time.Since(time.UnixMilli(st.At)) < time.Duration(a.Cfg.MailIntervalMins)*time.Minute {
		return
	}
	a.mailSync(ctx)
}

func (a *App) mailLastState() mailState {
	var st mailState
	if v, _ := a.DB.Get(mailKeyState); v != "" {
		json.Unmarshal([]byte(v), &st)
	}
	return st
}

// mailSync liest einmal das Postfach und vermerkt das Ergebnis; nie zwei Abrufe gleichzeitig.
func (a *App) mailSync(ctx context.Context) mailState {
	a.mailMu.Lock()
	defer a.mailMu.Unlock()
	st := mailState{At: store.Now()}
	n, skipped, err := a.fetchMails(ctx)
	st.New, st.Skipped = n, skipped
	if err != nil {
		st.Error = err.Error()
		logf("Mail-Eingang: %v", err)
	}
	data, _ := json.Marshal(st)
	if err := a.DB.Set(mailKeyState, string(data)); err != nil {
		logf("Mail-Eingang: Stand: %v", err)
	}
	a.hub.send("sendungen")
	return st
}

// fetchMails: neue Nachrichten seit der letzten UID; beim ersten Abruf die der letzten MAIL_SINCE_DAYS Tage.
func (a *App) fetchMails(ctx context.Context) (created, skipped int, err error) {
	if !a.mailConfigured() {
		return 0, 0, errors.New(a.T("Postfach nicht eingerichtet"))
	}
	c, err := mailDial(a.Cfg)
	if err != nil {
		return 0, 0, fmt.Errorf(a.T("Verbindung zum Postfach: %w"), err)
	}
	defer c.Close()
	stop := context.AfterFunc(ctx, func() { c.Close() })
	defer stop()
	if err := c.Login(a.Cfg.MailUser, a.Cfg.MailPassword).Wait(); err != nil {
		return 0, 0, fmt.Errorf(a.T("Anmeldung am Postfach: %w"), err)
	}
	sel, err := c.Select(a.Cfg.MailFolder, &imap.SelectOptions{ReadOnly: true}).Wait()
	if err != nil {
		return 0, 0, fmt.Errorf(a.T("Ordner %s: %w"), a.Cfg.MailFolder, err)
	}
	validity := strconv.FormatUint(uint64(sel.UIDValidity), 10)
	last := uint32(0)
	if v, _ := a.DB.Get(mailKeyUIDValidity); v == validity {
		if u, err := a.DB.Get(mailKeyLastUID); err == nil {
			n, _ := strconv.ParseUint(u, 10, 32)
			last = uint32(n)
		}
	}
	// Neuer Ordner oder neu nummeriert: von vorn (die Message-ID verhindert Doppelte).
	if err := a.DB.Set(mailKeyUIDValidity, validity); err != nil {
		return 0, 0, err
	}
	crit := &imap.SearchCriteria{}
	if last > 0 {
		var set imap.UIDSet
		set.AddRange(imap.UID(last+1), 0) // 0 = „*“
		crit.UID = []imap.UIDSet{set}
	} else {
		crit.Since = time.Now().AddDate(0, 0, -max(a.Cfg.MailSinceDays, 0))
	}
	found, err := c.UIDSearch(crit, nil).Wait()
	if err != nil {
		return 0, 0, fmt.Errorf(a.T("Suche im Postfach: %w"), err)
	}
	var uids []imap.UID
	for _, u := range found.AllUIDs() {
		if uint32(u) > last { // „n:*“ liefert immer mindestens die letzte Nachricht
			uids = append(uids, u)
		}
	}
	slices.Sort(uids)
	if len(uids) > mailMaxPerRun {
		uids = uids[:mailMaxPerRun]
	}
	if len(uids) == 0 {
		return 0, 0, nil
	}
	heads, err := c.Fetch(imap.UIDSetNum(uids...), &imap.FetchOptions{UID: true, Envelope: true, InternalDate: true}).Collect()
	if err != nil {
		return 0, 0, fmt.Errorf(a.T("Kopfzeilen: %w"), err)
	}
	slices.SortFunc(heads, func(x, y *imapclient.FetchMessageBuffer) int { return int(x.UID) - int(y.UID) })
	for _, h := range heads {
		if ctx.Err() != nil {
			return created, skipped, ctx.Err()
		}
		ok, err := a.takeMail(c, h)
		if err != nil {
			return created, skipped, err // UID-Stand bleibt davor: der nächste Abruf versucht sie erneut
		}
		if ok {
			created++
		} else {
			skipped++
		}
		if err := a.DB.Set(mailKeyLastUID, strconv.FormatUint(uint64(h.UID), 10)); err != nil {
			return created, skipped, err
		}
	}
	return created, skipped, nil
}

// takeMail übernimmt jede neue Nachricht als Notiz (Nutzer 02.12.2026: kein Überspringen nach Absender; Werbung
// sortiert das Entscheidungsmodell aus, persönliche Mails nie – mailPersonal); false = schon bekannt.
func (a *App) takeMail(c *imapclient.Client, h *imapclient.FetchMessageBuffer) (bool, error) {
	env := h.Envelope
	if env == nil || len(env.From) == 0 {
		return false, nil
	}
	from := env.From[0]
	addr := strings.ToLower(from.Addr())
	date := env.Date
	if date.IsZero() {
		date = h.InternalDate
	}
	if date.IsZero() {
		date = time.Now()
	}
	key := env.MessageID
	if key == "" {
		key = addr + "|" + date.UTC().Format(time.RFC3339) + "|" + env.Subject
	}
	sum := sha256.Sum256([]byte(key))
	id := hex.EncodeToString(sum[:16])
	if known, err := a.DB.MailKnown(id); err != nil || known {
		return false, err
	}
	section := &imap.FetchItemBodySection{Peek: true}
	msgs, err := c.Fetch(imap.UIDSetNum(h.UID), &imap.FetchOptions{UID: true, BodySection: []*imap.FetchItemBodySection{section}}).Collect()
	if err != nil {
		return false, fmt.Errorf(a.T("Nachricht %d: %w"), h.UID, err)
	}
	var raw []byte
	if len(msgs) > 0 {
		raw = msgs[0].FindBodySection(section)
	}
	body, perr := mailText(raw)
	sender := addr
	if from.Name != "" {
		sender = from.Name + " <" + addr + ">"
	}
	text := fmt.Sprintf("E-Mail von %s\nBetreff: %s\nDatum: %s\n\n%s", sender, env.Subject, date.Local().Format("02.01.2006 15:04"), body)
	if r := []rune(text); len(r) > mailMaxText {
		text = string(r[:mailMaxText]) + " …"
	}
	m := &store.Mail{MessageID: id, UID: uint32(h.UID), Sender: sender, Subject: store.Preview(env.Subject, 300), ReceivedAt: date.UnixMilli()}
	if perr != nil {
		m.Error = perr.Error()
	}
	at := date.UnixMilli()
	j := &store.Job{ID: store.NewID(), DeliveryID: "mail-" + id, Source: "mail", Trigger: "mail", Mode: "diktat",
		ReceivedAt: at, RecordedAt: at, State: store.StateNew, Transcript: text, TranscriptSource: "mail"}
	if _, err := a.DB.InsertJob(j); err != nil {
		return false, err
	}
	m.JobID = j.ID
	if _, err := a.DB.InsertMail(m); err != nil {
		return false, err
	}
	a.changed(j.ID)
	a.Wake()
	return true, nil
}

// reForward: Betreff einer weitergeleiteten Mail („Fwd:“, „Fw:“, „WG:“, „Wtr:“, auch mehrfach oder mit „Re:“ davor).
var reForward = regexp.MustCompile(`(?i)^\s*((re|aw)\s*:\s*)*(fwd?|wg|wtr)\s*:`)

// mailPersonal: persönliche Mail – Pflicht, nie als Werbung verworfen (Nutzer 02.12.2026): weitergeleitet (Betreff)
// oder von einem persönlichen Absender (MAIL_SENDERS). Die Sicherheitsprüfung gilt trotzdem.
func mailPersonal(sender, subject string, personal []string) bool {
	if reForward.MatchString(subject) {
		return true
	}
	addr := strings.ToLower(strings.TrimSpace(sender))
	if i, k := strings.LastIndexByte(addr, '<'), strings.LastIndexByte(addr, '>'); i >= 0 && k > i {
		addr = addr[i+1 : k]
	}
	return len(personal) > 0 && senderAllowed(addr, personal)
}

// senderAllowed: Adresse steht in der Liste, oder ihre Domain (auch als Subdomain: shipment.amazon.de zu amazon.de).
// Leere Liste: keine Prüfung, jede Mail wird übernommen (Nutzervorgabe 28.11.2026).
func senderAllowed(addr string, allowed []string) bool {
	if len(allowed) == 0 {
		return true
	}
	at := strings.LastIndexByte(addr, '@')
	if at < 0 {
		return false
	}
	domain := addr[at+1:]
	for _, s := range allowed {
		if strings.Contains(s, "@") {
			if s == addr {
				return true
			}
		} else if domain == s || strings.HasSuffix(domain, "."+s) {
			return true
		}
	}
	return false
}

// mailText: lesbarer Text einer Nachricht – text/plain, sonst HTML ohne Auszeichnung. Anhänge zählen nicht.
func mailText(raw []byte) (string, error) {
	if len(raw) == 0 {
		return "", errors.New("leere Nachricht")
	}
	r, err := mail.CreateReader(bytes.NewReader(raw))
	if err != nil && r == nil {
		return string(raw), err
	}
	var plain, htm string
	for {
		p, err := r.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			if plain != "" || htm != "" {
				break
			}
			return "", err
		}
		h, ok := p.Header.(*mail.InlineHeader)
		if !ok {
			continue
		}
		ct, _, _ := mime.ParseMediaType(h.Get("Content-Type"))
		if ct == "" {
			ct = "text/plain"
		}
		b, _ := io.ReadAll(io.LimitReader(p.Body, 2<<20))
		switch {
		case ct == "text/plain" && plain == "":
			plain = string(b)
		case ct == "text/html" && htm == "":
			htm = string(b)
		}
	}
	text := plain
	if strings.TrimSpace(text) == "" {
		text = htmlText(htm)
	}
	return tidyText(text), nil
}

// htmlText: sichtbarer Text eines HTML-Teils; Blöcke werden Zeilen, script/style/head fallen weg.
func htmlText(s string) string {
	z := html.NewTokenizer(strings.NewReader(s))
	var b strings.Builder
	skip := 0
	for {
		switch z.Next() {
		case html.ErrorToken:
			return b.String()
		case html.StartTagToken, html.SelfClosingTagToken:
			name, _ := z.TagName()
			switch string(name) {
			case "script", "style", "head", "title":
				skip++
			case "br", "p", "div", "tr", "li", "h1", "h2", "h3", "h4", "table":
				b.WriteByte('\n')
			case "td", "th":
				b.WriteByte(' ')
			}
		case html.EndTagToken:
			name, _ := z.TagName()
			switch string(name) {
			case "script", "style", "head", "title":
				if skip > 0 {
					skip--
				}
			case "p", "div", "tr", "li", "h1", "h2", "h3", "h4", "table":
				b.WriteByte('\n')
			}
		case html.TextToken:
			if skip == 0 {
				b.Write(z.Text())
			}
		}
	}
}

// tidyText: Leerraum je Zeile zusammenfassen, höchstens eine Leerzeile am Stück.
func tidyText(s string) string {
	var out []string
	blank := false
	for _, l := range strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n") {
		l = strings.Join(strings.Fields(strings.ReplaceAll(l, " ", " ")), " ")
		if l == "" {
			if !blank && len(out) > 0 {
				out = append(out, "")
			}
			blank = true
			continue
		}
		blank = false
		out = append(out, l)
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

// handleMailFetch: POST /api/mail/abruf – Postfach jetzt lesen; liefert den Stand.
func (a *App) handleMailFetch(w http.ResponseWriter, r *http.Request) {
	if !a.mailConfigured() {
		writeErr(w, 400, "ungueltig", a.T("Postfach nicht eingerichtet"))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	st := a.mailSync(ctx)
	writeJSON(w, 200, a.mailView(st))
}

// mailView: Stand des Postfachs für die Seite Sendungen.
func (a *App) mailView(st mailState) map[string]any {
	n, _ := a.DB.MailCount()
	adMu.Lock()
	ads, _ := a.adLoad()
	adMu.Unlock()
	return map[string]any{"eingerichtet": a.mailConfigured(), "takt": a.Cfg.MailIntervalMins, "zeit": st.At, "neu": st.New,
		"uebersprungen": st.Skipped, "fehler": st.Error, "mails": n, "werbung": len(ads)}
}

// handleMailCheck: POST /api/mail/pruefen – Empfang (IMAP: Anmeldung, Ordner) und Versand (SMTP: Anmeldung, nichts
// gesendet) testen. Optional {werte:{…}}: noch nicht gespeicherte Werte aus dem Fenster; leere Passwörter = gespeicherte.
func (a *App) handleMailCheck(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Werte map[string]string `json:"werte"`
	}
	readJSON(r, &in)
	cfg := *a.Cfg
	if len(in.Werte) > 0 {
		v := func(k, cur string) string {
			if x, ok := in.Werte[k]; ok && (strings.TrimSpace(x) != "" || !strings.Contains(k, "PASSWORD")) {
				return strings.TrimSpace(x)
			}
			return cur
		}
		n := func(k string, cur int) int {
			if x, err := strconv.Atoi(v(k, strconv.Itoa(cur))); err == nil {
				return x
			}
			return cur
		}
		cfg.MailHost, cfg.MailPort, cfg.MailUser, cfg.MailPassword = v("MAIL_IMAP_HOST", cfg.MailHost), n("MAIL_IMAP_PORT", cfg.MailPort), v("MAIL_USER", cfg.MailUser), v("MAIL_PASSWORD", cfg.MailPassword)
		cfg.MailFolder = v("MAIL_FOLDER", cfg.MailFolder)
		cfg.SMTPHost, cfg.SMTPPort, cfg.SMTPUser, cfg.SMTPPassword = v("MAIL_SMTP_HOST", cfg.SMTPHost), n("MAIL_SMTP_PORT", cfg.SMTPPort), v("MAIL_SMTP_USER", cfg.SMTPUser), v("MAIL_SMTP_PASSWORD", cfg.SMTPPassword)
		if cfg.MailFolder == "" {
			cfg.MailFolder = "INBOX"
		}
		cfg.SMTPUser = firstNonEmpty(cfg.SMTPUser, cfg.MailUser)
		cfg.SMTPPassword = firstNonEmpty(cfg.SMTPPassword, cfg.MailPassword)
	}
	ctx, cancel := context.WithTimeout(r.Context(), time.Minute)
	defer cancel()
	out := map[string]any{"imap": a.checkIMAP(ctx, &cfg)}
	if cfg.SMTPHost != "" {
		out["smtp"] = a.checkSMTP(&cfg)
	}
	writeJSON(w, 200, out)
}

func (a *App) checkIMAP(ctx context.Context, cfg *config.Config) map[string]any {
	fail := func(f string, err error) map[string]any {
		return map[string]any{"ok": false, "fehler": fmt.Sprintf(a.T(f), err)}
	}
	if cfg.MailHost == "" || cfg.MailUser == "" || cfg.MailPassword == "" {
		return map[string]any{"ok": false, "fehler": a.T("Postfach nicht eingerichtet")}
	}
	c, err := mailDial(cfg)
	if err != nil {
		return fail("Verbindung zum Postfach: %v", err)
	}
	defer c.Close()
	stop := context.AfterFunc(ctx, func() { c.Close() })
	defer stop()
	if err := c.Login(cfg.MailUser, cfg.MailPassword).Wait(); err != nil {
		return fail("Anmeldung am Postfach: %v", err)
	}
	sel, err := c.Select(cfg.MailFolder, &imap.SelectOptions{ReadOnly: true}).Wait()
	if err != nil {
		return map[string]any{"ok": false, "fehler": fmt.Sprintf(a.T("Ordner %s: %v"), cfg.MailFolder, err)}
	}
	c.Logout()
	return map[string]any{"ok": true, "nachrichten": sel.NumMessages}
}

// checkSMTP meldet sich am Versandserver an (465 = TLS, sonst STARTTLS) und trennt ohne zu senden.
func (a *App) checkSMTP(cfg *config.Config) map[string]any {
	if err := smtpLogin(cfg); err != nil {
		return map[string]any{"ok": false, "fehler": fmt.Sprintf(a.T("Versand: %v"), err)}
	}
	return map[string]any{"ok": true}
}

// smtpLogin: Verbindung und Anmeldung am SMTP-Server (für den späteren Versand; heute nur der Test).
func smtpLogin(cfg *config.Config) error {
	addr := net.JoinHostPort(cfg.SMTPHost, strconv.Itoa(cfg.SMTPPort))
	d := &net.Dialer{Timeout: 30 * time.Second}
	var conn net.Conn
	var err error
	if cfg.SMTPPort == 465 {
		conn, err = tls.DialWithDialer(d, "tcp", addr, &tls.Config{ServerName: cfg.SMTPHost})
	} else {
		conn, err = d.Dial("tcp", addr)
	}
	if err != nil {
		return err
	}
	conn.SetDeadline(time.Now().Add(time.Minute))
	c, err := smtp.NewClient(conn, cfg.SMTPHost)
	if err != nil {
		conn.Close()
		return err
	}
	defer c.Close()
	if cfg.SMTPPort != 465 {
		if ok, _ := c.Extension("STARTTLS"); !ok {
			return errors.New("Server bietet kein STARTTLS")
		}
		if err := c.StartTLS(&tls.Config{ServerName: cfg.SMTPHost}); err != nil {
			return err
		}
	}
	if err := c.Auth(smtp.PlainAuth("", cfg.SMTPUser, cfg.SMTPPassword, cfg.SMTPHost)); err != nil {
		return err
	}
	return c.Quit()
}

// handleMailState: GET /api/mail – Stand des Postfachs (Benutzereinstellungen › E-Mail).
func (a *App) handleMailState(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, a.mailView(a.mailLastState()))
}
