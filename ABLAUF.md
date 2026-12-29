# Abläufe

Kurzüberblick über die wichtigsten Abläufe. Bedienung und Installation: [README.md](README.md), [docs/usage.md](docs/usage.md).

Stände eines Auftrags: `neu` → `transkribiert` → (`zugeordnet`, nur Planung) → `bearbeitet` → `fertig`. Jeder Schritt wird gespeichert; nach Neustart oder Fehler läuft nur der offene Schritt neu.

## Aufnahme vom Pebble (Notiz)

1. Pebble-App → `POST /api/v1/webhooks` (Webhook der Art `pebble`, siehe „Webhook-Eingang“; multipart: `audio`, `transcription`, `recordedAt`; Token-Header und HMAC-Signatur).
2. Prüfen: Rate-Limit → Token → Größe (`HOOK_MAX_MB`) → Signatur und Zeitfenster (5 min). Bekannte Zustellung → `200`, nichts doppelt.
3. Audio verschlüsselt speichern → Auftrag anlegen → erst dann `200`. Speicherfehler → `507`, die Pebble-App wiederholt.
4. Transkription nach der eingestellten Reihenfolge (Cloud, Whisper lokal oder Pebble-Transkript). Leer oder weniger als zwei Wörter → Fehlaufnahme, ohne KI (nur Notizen, nicht Planung/Textantwort).
5. Entscheidungsmodell (falls eingerichtet) → KI-Auswertung: Titel, Kurzfassung, Eckdaten, Hinweise, Quellen, Tags, ggf. Termin oder Rückfragen.
6. Einsortieren in Gruppe und Liste → `fertig` → Live-Update an offene Web-Apps.

## Aufnahme vom Pebble (Planung)

1. Schritte 1–4 wie bei der Notiz.
2. Zuordnung zu einer offenen Planung („Weiter …“, Entscheidungsmodell oder KI), sonst neue Planung.
3. Recherche mit Websuche (Tiefe und Kostenlimit einstellbar) → neuer Stand der Planung; jede Runde bleibt als Version erhalten.
4. Rückfragen der KI lassen sich in der Web-App beantworten → neue Runde.
5. Planungen schließen sich von selbst nach `PLANNING_AUTOCLOSE_DAYS` ohne neue Runde.

## Aufnahme in der Web-App

1. „+“ → Text oder Sprachaufnahme (max. 60 s, mono, Opus 64 kbit/s).
2. Während der Aufnahme: je Sekunde ein Teil → `POST /api/aufnahmen/{client_id}/teil?n=k` (nur im Server-Speicher, 15 min).
3. Stopp → „Wird gesendet …“, Fenster schließt; ganze Datei in den Ausgang (IndexedDB) → `POST /api/notizen` mit `strom=<Teile>`.
4. Server setzt die Teile zusammen; fehlt einer → 409 `strom_unvollstaendig` → App schickt die ganze Datei. Lokal gelöscht erst nach 200.
5. Ohne Verbindung bleibt der Eintrag vorgemerkt; neuer Versuch bei Verbindung, sonst alle 10 min.
6. Weiter wie Notiz vom Pebble ab Transkription. Web-Aufnahmen zählen nicht zur Ring-Nutzung. Gleich für KI-Anweisung und Antwort.

## Wischen auf der Detailseite

1. Links = nächste (ältere), rechts = vorige Notiz/Planung.
2. Reihenfolge der Ausgangsansicht (Verlauf mit Filter, Suche, Liste); ohne sie (Neuladen) `GET /api/verlauf/nachbarn`.
3. Nach dem Öffnen: Nachbarn (±1) als JSON vorladen (ohne Medien), Vorschau daraus bauen.
4. Beim Ziehen gleitet die Vorschau mit; am Ende der Reihe bewegt sich nichts.
5. „Zurück“ führt weiter zur Ausgangsansicht.

## KI-Channels und Prompts

1. Status → KI: Zugänge anlegen (OpenAI-kompatibel, lokal, SearXNG).
2. Je **Channel** (Transkription, Aufwand niedrig/mittel/hoch, Webrecherche, Bilder, Entscheidung) eine Reihenfolge mit Modell, Preisen und Monatslimit. Channels sind allgemein – welche Aufgabe auf welchem Channel läuft, bestimmt die Prompt-Zuordnung.
3. Jede KI-Aufrufstelle ist ein **Prompt** mit fester Kennung (Registry `internal/config/prompts.go`: Titel, Einsatzort, Vorgabe-Channel). Status → KI → Prompts zeigt je Channel die Prompts und stellt je Prompt den Channel um (`KI_PROMPT_CHANNELS`, nur Abweichungen); feste Prompts (Transkription, Bilder, Entscheidungen) sind API-gebunden.
4. Aufruf: Prompt → Channel → erster Eintrag unter seinem Limit; Fehler oder Limit → nächster. Jede Anfrage steht im Protokoll (`ai_requests`) mit Channel, Prompt, Modell, Tokens, Kosten und – bei Entscheidungen – der Antwort.
5. Migration von 4.10 (KI_BEREICHE): kurztitel → aufwand-niedrig, auswertung → aufwand-mittel, aufwand-hoch = Kopie der Auswertung (neue Eintrags-Kennungen, eigenes Limit), Mail-Einträge inaktiv an aufwand-niedrig. KI_BEREICHE bleibt für ein Downgrade stehen; gespeichert wird KI_CHANNELS beim ersten Speichern der KI-Seite.

### Welcher Prompt läuft über welchen Channel (Vorgaben)

```mermaid
flowchart LR
  subgraph Notizen
    N1[Diktat auswerten · lists.go] --> P_na(notiz_auswertung)
    N2[Vorab entscheiden · lists.go] --> P_ne(notiz_entscheidung)
    N0[Aufnahme · transkription.go] --> P_t(transkription)
  end
  subgraph Planung
    L1[Runde zuordnen · plan.go] --> P_pz(planung_zuordnung)
    L2[Vorab entscheiden · plan.go] --> P_pe(planung_entscheidung)
    L3[Recherche · plan.go] --> P_pr(planung_recherche)
    L4[Einsortieren · groups.go] --> P_pi(planung_einsortieren)
    L5[Einsortieren vorab · groups.go] --> P_ie(einsortieren_entscheidung)
  end
  subgraph Mail und Sendungen
    M1[Mail lesen · mailpruefung.go] --> P_ml(mail_lesen)
    M2[Mail pruefen · mailpruefung.go] --> P_mp(mail_pruefung)
    M3[Sendung erkennen · sendungen.go] --> P_ma(mail_auswertung)
    M4[Paket zuordnen · sendungen.go] --> P_sz(sendung_zuordnen)
    M5[Details · sendung_details.go] --> P_sd(sendung_details)
  end
  subgraph Listen und Gedaechtnis
    G1[Beschreibungen · groups.go] --> P_be(beschreibungen)
    G2[Lernlauf · memory.go] --> P_ll(lernlauf)
    G3[Beobachtungen · memory.go] --> P_bo(beobachtungen)
  end
  subgraph Nachtrag CLI
    C1[Notizen einsortieren · groups.go] --> P_ni(nachtrag_einsortieren)
    C2[Vorab entscheiden · groups.go] --> P_nd(nachtrag_entscheidung)
    C3[Termine nachtragen · termine.go] --> P_tn(termin_nachtrag)
  end
  subgraph Agent
    A1[Kurztitel · agent.go] --> P_ak(agent_kurztitel)
    A2[Freigabe erklaeren · agent.go] --> P_fe(freigabe_erklaerung)
    A3[Nur-Lesen-Pruefung · agent.go] --> P_ap(agent_pruefung)
    A4[Schritt passt · agent_passt.go] --> P_as(agent_passt)
  end
  subgraph Medien
    D1[Bild erzeugen · medien.go] --> P_bi(bild_erzeugen)
    D2[Trailer suchen · medien.go] --> P_tr(trailer_recherche)
  end
  P_t --> C_T[[transkription]]
  P_ml & P_pz & P_be & P_tn & P_ak & P_fe --> C_L[[aufwand-niedrig]]
  P_na & P_ma & P_sz & P_sd & P_pi & P_ni & P_bo --> C_M[[aufwand-mittel]]
  P_ll --> C_H[[aufwand-hoch]]
  P_pr & P_tr --> C_R[[recherche]]
  P_ne & P_mp & P_pe & P_ie & P_nd & P_ap & P_as --> C_E[[entscheidung]]
  P_bi --> C_B[[bilder]]
```

## Preisliste von OpenAI

1. Start: gespeicherte Liste aus kv `openai-preisliste` laden (fehlt sie, gelten die Preise im Code).
2. Stündlich prüfen: OpenAI-Zugang da und Liste älter als 30 Tage → Preisseite (developers.openai.com/api/docs/pricing) abrufen, höchstens ein Versuch je Tag; „Prüfen“ am OpenAI-Zugang ruft sofort ab.
3. Tabellen der Seite auswerten: Text Standard-Stufe (Eingabe, Cache, Ausgabe), Bilder (Text-Eingabe, Bild-Ausgabe), Transkription je Minute, Websuche je 1000 Aufrufe.
4. Fehlt ein Textmodell der Auswahl → Fehler ins Log, alte Liste bleibt.
5. Sonst speichern, geänderte Preise ins Log, Router mit neuen Preisen tauschen; Einträge tragen keine eigenen Preise.

## Vorlage der Modellwahl (OpenRouter)

1. Eintragsseite → Filter: Schieber je Bewertung (mind. n von 5, nur mit Statistik) und Preis (höchstens n von 3) → „Als Vorlage speichern“.
2. Wochenlauf (stündlich geprüft, fällig nach 7 Tagen) oder „Jetzt prüfen“: Katalog neu von OpenRouter, Bewertungen von pebble-admin.
3. Je Eintrag mit Vorlage: bestes passendes Modell (erste Kennzahl, Gleichstand → günstiger, Datenschutz gilt mit); gewähltes fehlt, passt nicht mehr oder ist schlechter → Vorschlag.
4. Neuer Vorschlag → Push an Admins (Kanal „KI-Modelle“), je Eintrag und Modell einmal.
5. Eintragsseite: Vorschlag mit „Übernehmen“ (Modell wechseln) oder „Verwerfen“ (bleibt aus bis zu einem anderen Vorschlag); nie selbsttätiger Wechsel.

## Entscheidungsmodell (Bereich Entscheidung)

Nur mit Eintrag im Bereich Entscheidung (OpenRouter-Decisions-API); Antwort gilt ab `DECISION_MIN_CONFIDENCE` (Vorgabe 0,7), sonst entscheidet die KI wie bisher.

1. Notiz, vor der Auswertung, eine Anfrage: Typ (Termin/Notiz), Inhalt, „passt eine vorhandene Liste?“ und welche (`L<n>`).
2. Sichere Liste → Auswertung sieht nur diese Liste und muss sie nehmen; Vorrang behalten „Liste N“ im Diktat, Anweisungen des Nutzers und die Liste einer Bezugsnotiz. Sicher kein Termin → `art` termin gilt nicht.
3. Abgeschlossene Planung und Nachtrag alter Notizen: „passt eine Liste?“ + welche → sicher: direkt einsortiert, sonst KI-Anfrage.
4. Planungs-Runde: „setzt eine offene Planung fort?“ + welche → sicher ja: angehängt (`entscheidung`), sicher nein ohne „Weiter“: neue Planung, sonst KI-Zuordnung.
5. Antworten (mit Sicherheit) stehen an der Notiz unter `entscheidung` und je Anfrage im Protokoll (`ai_requests.answer`, kompaktes JSON je Frage); Kosten zählen zur Notiz bzw. Runde.

## Listen, Gruppen, Tags

1. Die KI legt Gruppen und Listen selbst an und sortiert jede Notiz als Punkt ein; Listen haben eine feste Nummer `L<n>`, Punkte die Nummer `#N` ihrer Notiz.
2. Steht ein Punkt schon in der Liste (andere Notiz oder Planung), kommt er nicht doppelt hinein; die Notiz bleibt unter Notizen, markiert „Doppelt“ mit Link aufs Original.
3. Erneute Auswertung (Rückfrage, Wortlaut, Neu-Transkription, Anweisung): die alten Punkte fallen erst weg, wenn die neue Auswertung vorliegt; eine von Hand gewählte Liste gilt weiter (bis zu einer neuen Anweisung), Haken gleicher Punkte bleiben.
4. Von Hand: Notiz → „In Liste“, Liste/Gruppe bearbeiten. Korrekturen landen als Vorschlag im Gedächtnis.
5. Tags: Auswahl aus dem Vorrat, neue nur als Vorschlag zum Übernehmen.

## Gedächtnis und Begriffe

1. Gedächtnis: allgemeiner Kontext über den Nutzer (Schreibweisen, Themen, Vorlieben). Neues entsteht als Vorschlag und gilt erst nach Bestätigung.
2. Wöchentlicher Lernlauf oder „Jetzt lernen“.
3. Begriffsliste für die Spracherkennung: von Hand, aus Korrekturen am Wortlaut oder von der KI; wird bei jeder Transkription mitgesendet.

## Termine

1. Erkennt die Auswertung einen Zeitpunkt, wird die Notiz zum Termin mit Erinnerung (Web-Push); Beginn und Erinnerung stehen in `appointments` (Verweis `job_id` auf die Notiz).
2. Verlauf zeigt verpasste, heutige und kommende Termine; bestätigen per Wischen oder auf der Detailseite.
3. Kalender-Abo: Status → Kalender-Abo → geheimer iCal-Link.

## Mail-Eingang und Sendungen

1. Worker je Nutzer, alle `MAIL_INTERVAL_MINUTES` (oder „Postfach jetzt lesen“ → `POST /api/mail/abruf`): IMAP-Login, Ordner nur lesend.
2. Nur UIDs nach der letzten (`kv mail:uid`, neu bei anderer UIDVALIDITY); erster Abruf: letzte `MAIL_SINCE_DAYS` Tage.
3. Jede Mail wird gelesen (kein Absenderfilter). Message-ID schon in `mails` → überspringen. Persönlich = Betreff Fwd:/Fw:/WG:/Wtr: oder Absender in `MAIL_SENDERS` → nie als Werbung verworfen (Sicherheitsprüfung bleibt).
4. Text holen (text/plain, sonst HTML ohne Auszeichnung) → Notiz mit Quelle `mail` + Zeile in `mails`.
5. Vorstufe 1 „E-Mail lesen“ (günstiges Modell, sonst Kurztitel): Fakten als Text + verdächtige Stellen. Vorstufe 2 Entscheidungsmodell: gefährlich? Bestellung oder Notiz? Gefährlich (sicher) → angehalten bis „Freigeben“ (Stellen entfernbar, Auswertung dann mit Warnung). Ohne/unsicher → weiter mit Vermerk.
5a. Auswertung: sicher Notiz → Notiz-Auswertung; sonst Mail-KI liest Pakete (Händler, Bestellnr., Paketdienst, Sendungsnr., Artikel, Status); auch Meldungen ohne Versandstand (Zahlungsstatus, Bearbeitung) → „bestellt“. Keine → gewöhnliche Notiz.
6. Zuordnung je Paket: gleiche Sendungsnr. → dieselbe Sendung; sonst gleiche Bestellnr. (eine offene → die; Teillieferung/mehrere → KI-Zuordnung, im Zweifel „unklar“ ohne Statuswechsel; alle erledigt → ebenso unter diesen); sonst neu.
7. Stand nur übernehmen, wenn nicht älter als der bisherige (auch gegen Stand von Hand). Jede Sendung gehört zu einer Notiz (`shipments.job_id`): die Mail, die sie anlegt (über MCP ohne Mail: neue Notiz). Mails, die nur einen Stand melden, hängen an dieser Notiz (`jobs.parent_id`) und stehen nicht eigens im Verlauf. Erledigt und Papierkorb trägt die Notiz; erledigt setzt nur der Nutzer.
7a. Listen: je Artikel ein Punkt „Stand: Artikel“ in Gruppe „Bestellungen“, Liste je Shop (`list_items.job_id` + `shipment_id`); Abhaken wie bei jeder Notiz. Anzeige: Verlauf (Alles und Reiter „Sendungen“), Detail = Notiz-Detail.
8. Push (Kanal Sendungen) bei frischem Stand: zugestellt, abholbereit, Problem, späterer Liefertag.
9. MCP `sendungen_melden` (Agent liest ein beliebiges Postfach): Zuordnung id > Sendungsnr. > Bestellnr.; unklar → Kandidaten zurück, kein KI-Aufruf. Mit `details`: Text an Wortlaut der Sendungs-Notiz → KI im Hintergrund → Eckdaten (gleichnamige ersetzt) + Links (nur wörtlich im Text; Art verfolgung/bestellung/sonstiges).
9a. KI-Anweisung an einer Sendungs-Notiz → eigener Weg (`instructShipments`, nie Notiz-Auswertung): KI liest Status, Zeit, Daten → Sendung (Stand „von Hand“, überschreibt) → Listenpunkte, Titel, Eckdaten ziehen nach. Wortlaut-Korrektur an gemeldeten Sendungen ändert die Sendung nicht.
10. Benutzer › E-Mail: Verbindung (IMAP, SMTP für späteren Versand) im Fenster, Prüfen ohne Speichern (`POST /api/mail/pruefen`).

## Bearbeiten und Löschen

1. Wortlaut korrigieren, neu transkribieren, KI-Anweisung je Notiz → Neuauswertung.
2. Löschen legt in den Papierkorb (wiederherstellbar); endgültig nach `TRASH_RETENTION_DAYS` oder von Hand.
3. Leere Aufnahmen werden nach `EMPTY_RETENTION_HOURS` gelöscht.
4. Fehler: automatische Wiederholung mit wachsendem Abstand, danach „Erneut starten“.

## Anmeldung und Nutzer

1. Erste Einrichtung: Assistent im Browser (nur in den ersten Minuten nach dem Start), 6 Schritte mit Zusammenfassung → erster Admin legt einen Passkey an → Wiederherstellungscode (bei mehreren Admins zusätzlich der Code des Systemschlüssels).
2. Weitere Geräte per 4-stelligem Code, weitere Nutzer per Einladungslink.
3. Daten je Nutzer verschlüsselt; Wiederherstellungscode für den Schlüssel.
4. Neuer Code (Benutzer `/konto`, bis 10 min nach Passkey-Anmeldung) → neuer Schlüssel + Code in `KEY_DIR/<id>.key.neu` → Daten gesperrt, Backups warten → Aufnahmen/Bilder (`*.enc`) einzeln neu verschlüsselt → `daten.db` per VACUUM INTO neu, getauscht → system.db, Schlüsseldatei, Systemschlüssel-Bindung → `.key.neu` weg, Daten offen, Code einmal anzeigen → neues Backup. Fortschrittsbalken; Abbruch: beim Start oder per „Fortsetzen“ weiter, jeder Schritt wiederholbar.

## API-Token und MCP

1. Benutzer `/konto` → „App verbinden“ (`/konto/verbinden`) → App wählen → OAuth-Schritte oder Token mit Namen erzeugen (beliebig viele, je App eines) → Befehl/Beispiele mit eingesetztem Token → Liste unter „Apps und Zugänge“, einzeln löschen.
2. Ein API-Token erlaubt lesenden Zugriff auf Listen und Einträge sowie das Abhaken von Punkten.
3. `POST /api/v1/mcp` (JSON-RPC) mit API-Token oder OAuth: Listen, Termine, Suche, Notizen lesen und importieren, Listen aufräumen (nur mit Bestätigung).
3a. MCP gezielt bearbeiten, ohne KI (`State`/Wortlaut bleiben, Werte 1:1, Antwort = gespeicherter Stand): `notiz_bearbeiten` (Titel → `jobs.title` + Auswertung; Text → `notiz`) · `punkt_bearbeiten` (Menge/Einheit vorn in den Text) · `punkt_hinzufuegen` (Liste der übrigen Punkte, sonst `liste` → Liste von Hand) · `punkte_loeschen` (erst alle Kennungen auflösen, dann löschen; Antwort mit neuen Kennungen) · `notiz_loeschen` (Papierkorb samt Punkten). Auswertung (`punkte`) wird mitgezogen, Joplin-Notiz neu geschrieben.
3b. Anhänge (beliebige Dateien bis `ANHANG_MAX_MB`, Vorgabe 25): Web-App Notiz → Mehr → „Anhänge“ (eigene Seite: hochladen, umbenennen, löschen) bzw. MCP `anhang_hinzufuegen` (Base64 oder öffentliche URL über `publicHTTP`) → Datei verschlüsselt nach `MEDIA_DIR/<id>/anhaenge/JJJJ/MM/<JJJJMM>-<32hex>.enc` → Eintrag in der Auswertung (`anhaenge`, bleibt bei Neuauswertung) → Notiz zeigt Links (neues Fenster) `GET /api/eintraege/{id}/anhaenge/{datei}/{name}`: PDF, Bilder, Text, Audio/Video im Browser, alles andere (auch HTML/SVG) als Download mit Sandbox-CSP. MCP `anhaenge`/`anhang_lesen` (Text bis 1 MB, sonst Datei bis 10 MB als Base64-Ressource), `anhang_bearbeiten`, `anhaenge_loeschen` (Datei sofort weg). Verwaiste Dateien (Notiz endgültig gelöscht) räumt der Tageslauf nach 24 h weg; Backup nur mit Medien (wie Bilder); Joplin bekommt nur die Liste der Namen.
4. Externe Quellen können per `POST /api/eintraege` Text-Notizen anlegen.

## Updates und Backups

1. Die App prüft Releases des eingestellten Kanals (stable, beta, nightly) → Status → Updates → „Installieren“.
2. Der Updater sichert den laufenden Stand, lädt das Release, prüft `SHA256SUMS`, startet neu und rollt bei Fehler zurück.
3. Datenbank-Migrationen laufen beim Start; ein neuerer DB-Stand als das Programm verhindert den Start.
4. Backups geplant oder von Hand; Wiederherstellen über die Statusseite.
5. Docker: Updates per `docker pull`; Wiederherstellen beim nächsten Start.

## Anonyme Statistik

1. Optional (Admin-Schalter): monatlich verschlüsselt App-ID, Version und Ring-Nutzung je anonymem Ring-Hash.
2. Ohne eingebauten Empfänger ist die Funktion aus.
3. Zweiter Schalter „KI-Tokens und Modelle senden“ (TELEMETRY_AI, Vorgabe an, nur mit Statistik): jeder Statistik-Bericht (Monats- und Sofort-Bericht) trägt `ki` = Fenster tag/woche/monat (1, 7, 30 Tage) je Modell und Channel mit Anfragen und Tokens (kein Datum, keine Kosten, kein Anbieter).
4. Empfänger (pebble-admin) prüft die Felder, ersetzt alle Zeilen der Installation in `ki_nutzung`; Stände älter als 35 Tage zählen nicht. statistik.json: je Fenster und Channel die Top-3-Modelle (nach Anfragen; gleiches Modell über verschiedene Anbieter zusammengezählt, Name ohne Anbieter-Präfix) mit Tokens je Anfrage und `preis_anfrage` = Ø-Tokens × heutiger Preis aus dem OpenRouter-Katalog (pebble-admin holt ihn täglich).
5. App holt `ki_channels` mit der Lebensdauer (6 h zwischengespeichert; nur wer selbst KI-Daten sendet, bekommt sie), zeigt sie unter Statistik mit Tabs 1 Tag / 1 Woche / 1 Monat: je Channel eine Karte: Anteilsbalken der Anfragen, je Modell Kosten je Anfrage als Spanne Min–Max der Installationen mit Ø und schwarzem Strich für die eigene Installation (eigene Tokens `ki_eigene` × Preise des Empfängers), Tokens unter „Erweitert“.

## Webhook-Eingang

1. Benutzer › Webhooks: anlegen (Name, Art `pebble` | `sendungen` | `notiz`). Token-Hash in `user_tokens` (Art `hook`, Id = Kennung des Webhooks), Name/Token/Secret im kv `webhooks` der Nutzer-DB. Der Zugang der Pebble-App ist der erste Eintrag (einmalig aus `pebble_zugang` übernommen).
2. Absender → `POST /api/v1/webhooks`: Token-Header → Rate-Limit (`HOOK_RATE_PER_MIN` je Adresse; mit gültigem Token je Webhook das Zehnfache) → Nutzer-DB offen (sonst `503`) → Größe → Kopfdaten `X-Webhook-Version/-Event-Id/-Event/-Timestamp/-Test/-Signature` (Pebble-App: `X-Index-*`) → Signatur (HMAC-SHA256 über `v1\n<Zeit>\n<Kennung>\n<Ereignis>\n<0|1>\n<Körper>`) und Zeitfenster (5 min).
3. Stand je Webhook im kv `webhook_stand:<id>`: letzter Empfang, bei Ablehnung der Grund; eine angenommene Zustellung räumt den Fehler ab.
4. Test-Zustellung: nur Stand (Pebble-App zusätzlich „Letzter Test“).
5. Art `pebble`: Aufnahme wie unter „Aufnahme vom Pebble“.
6. Körper der übrigen Arten: `{version: 1, id, type, data}`. Art `notiz`: `data.text` → Notiz (Quelle `webhook`), normale Auswertung; Doppelte über `delivery_id`.
7. Art `sendungen` (`order.*`, `shipment.*`, `return.*`, `account.*`): Ereignis-Kennung merken (kv `webhook_events:<id>`; bekannt → `200` ohne Wirkung, gescheitert → wieder frei). `account.*` → Meldung am Webhook + Push.
8. Zuordnung: Kennung des Absenders `shipment_id` (kv `webhook_refs:<id>`) → gleiche Sendungsnummer → die eine noch freie offene Sendung der Bestellung (auch aus Mail oder MCP) → keine da: neues Paket. Stand nur, wenn nicht älter. Unbekannter Status → `422`.
8a. Mehrere kämen in Frage: `200` „wird zugeordnet“, das Ereignis wird ein Eintrag (Quelle `webhook`), der Worker lässt die KI zuordnen (`sendung_zuordnen`, wie bei Mails). Zugeordnet → Eintrag hängt an der Notiz der Sendung; unklar → kein Statuswechsel, Hinweis an den Sendungen. Folge-Ereignisse desselben Pakets warten in derselben Reihe.
8b. Keine doppelten Sendungen über Mail, MCP und Webhook: Führt ein Webhook-Absender Pakete einer Bestellung, legen Mail und MCP dort kein weiteres an – Mail: KI-Zuordnung, MCP: Rückfrage mit Kandidaten.
8c. Mail des Paketdienstes ohne Bestellnummer → eigener Eintrag. Nennt eine spätere Meldung (Webhook, Mail, MCP) Bestell- und Sendungsnummer → er geht im einen Eintrag der Bestellung ohne Sendungsnummer auf (auch erledigt – ein neuer Stand öffnet ihn wieder; Artikel und Adresse bleiben, Mail hängt daran). Mehrere Einträge in Frage: kein Aufgehen.
8d. Ändern sich die Artikel einer Sendung (z. B. Bestellung in mehreren Paketen), zieht der automatische Notiztitel nach; ein Titel von Hand oder von der KI bleibt.
9. `shipment.photo_available`: Foto (base64 in `data.photo.data`) verschlüsselt an die Sendungs-Notiz, höchstens 2.

## Adressen von außen

1. Alle Eingänge liegen versioniert unter `/api/v1/…`: Webhooks `/api/v1/webhooks` (bis 4.10 `/api/v1/pebble/hook`: läuft weiter und zeigt „Adresse geändert“), Kalender-Abo `/api/v1/calendar/<token>.ics`, MCP `/api/v1/mcp` mit OAuth unter `/api/v1/oauth/…`, Rücksprung von OpenRouter `/api/v1/ai/connect/openrouter`. Die Einrichtung nennt nur diese.
2. Neue Version (`/api/v2/…`): die vorige bleibt gültig, jeder Aufruf wird gezählt, und die Web-App zeigt „Adresse geändert“ mit der neuen Adresse (30 Tage nach dem letzten Aufruf; „Erledigt“ blendet aus). Die Adressen vor v1 gibt es nicht mehr.

## Ring-Gesten (Belegung)

1. Benutzer → Pebble-App → Ring-Gesten: Karten ziehen → `PUT /api/gesten` (`halten`, `klick_halten`; je mindestens eine Aktion, Rest inaktiv). Ohne eigene Belegung gilt die Wahl aus der Einrichtung.
2. Aufnahme kommt an → Belegung der Geste wird an ihr gespeichert; spätere Änderungen gelten nur für neue Aufnahmen.
3. Nur Planung → Planung. Nur Aktion → direkt an den Agenten (keiner gekoppelt → Notiz mit Hinweis). Nur Notiz bzw. Termin → feste Vorgabe der Auswertung.
4. Mehrere → Entscheidungsmodell, sonst die KI-Auswertung wählt unter genau diesen; die Reihenfolge zählt mit (je Platz weiter unten × 0,8, gibt bei knappen Fällen den Ausschlag). Planung → die Notiz wird zur Planungsrunde, eine neue Planung übernimmt ihre Nummer.
5. Eine KI-Anweisung an der Notiz hebt die Vorgabe auf.

## Aktion (Befehl an den Agenten)

Jeder Nutzer mit gekoppeltem Agenten (Benutzer → Agent). Einrichten: Kurz-Code in der Web-App → `install.sh --agent ADRESSE CODE` (oder `pebble-webhook agent koppeln`) → `POST /api/agent/geraet/koppeln` tauscht ihn gegen das Agent-Token, schreibt `~/.config/pebble-agent/env`, startet `pebble-agent.service`. Einstellungen (Umgebung, Limits, erlaubte Befehle) gehen mit jedem Auftrag mit. Details: docs/agent.md.

1. Agent verbindet sich ausgehend: `GET /api/agent/geraet/strom` (SSE, Bearer Agent-Token); nach dem Verbinden kommen alle offenen Aufträge.
2. Diktat → Entscheidungsmodell: Typ „Aktion“ sicher → ohne KI-Auswertung Notiz Art Aktion + Auftrag; sonst erkennt die KI-Auswertung `art: aktion`.
3. Server schiebt den Auftrag per SSE an den Agenten (offline: wartet bis zum Verbinden).
4. Agent startet `claude -p` (eigene Einstellungen, MCP aus `PEBBLE_AGENT_MCP`), meldet jeden Schritt: `POST /api/agent/geraet/auftraege/{id}` → Live-Log in der Notiz.
5. Vor jedem Werkzeug PreToolUse-Hook (`pebble-webhook agent-hook`): lesend → sofort; sonst Freigabe in der Notiz + Push (Kanal Agent); Ablehnen oder 10 min ohne Antwort → Schritt fällt weg.
6. Ende/Fehler → Ergebnis an der Notiz + Push; „Aktion abbrechen“ beendet den laufenden claude-Prozess.

