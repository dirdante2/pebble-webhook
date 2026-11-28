package app

import (
	"context"

	"pebble-webhook/internal/store"
)

// transcribeUpload: eine gesprochene Eingabe aus der Web-App (z. B. KI-Anweisung) sofort in Text umwandeln.
// Die Aufnahme bleibt nur im Speicher (nie unverschlüsselt auf der Platte); die Kosten zählen zur Notiz j.
func (a *App) transcribeUpload(ctx context.Context, j *store.Job, audio []byte, mimeType string) (string, error) {
	text, _, _, err := a.transcribeAudio(ctx, "eingabe"+audioExt(mimeType), audio, mimeType, &j.CostTranscribe)
	return text, err
}
