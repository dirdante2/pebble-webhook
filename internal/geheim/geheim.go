// Package geheim maskiert Zugangsdaten in Texten, die angezeigt, gespeichert oder an ein Modell gegeben werden
// (Befehle und Ausgaben des Server-Agenten).
package geheim

import "regexp"

const mask = "***"

var (
	// Authorization: Bearer xyz / Basic xyz, auch ohne Kopfzeile ("Bearer xyz").
	reBearer = regexp.MustCompile(`(?i)\b(bearer|basic|token)(\s+)[A-Za-z0-9._~+/=-]{8,}`)
	// name=wert, name: wert, "name": "wert" für typische Schlüsselnamen.
	reKeyVal = regexp.MustCompile(`(?i)((?:api[_-]?key|apikey|access[_-]?token|refresh[_-]?token|auth[_-]?token|token|secret|password|passwort|passwd|pwd|key)["']?\s*[=:]\s*["']?)[^\s"'&,;]{4,}`)
	// mysql -pGeheim, sshpass -p Geheim
	reDashP = regexp.MustCompile(`(\b(?:mysql|mysqldump|mariadb|sshpass)\b[^\n|;&]*?\s-p\s?)[^\s"']+`)
	// URL mit Zugangsdaten: https://nutzer:pass@host
	reURLCred = regexp.MustCompile(`(://[^/\s:@]+:)[^/\s@]+@`)
	// Lange Hex- oder Base64-Folgen (Schlüssel, Tokens).
	reLongHex = regexp.MustCompile(`\b[0-9a-fA-F]{32,}\b`)
	reLongB64 = regexp.MustCompile(`\b[A-Za-z0-9_-]{40,}\b`)
)

// Mask ersetzt erkennbare Zugangsdaten durch ***.
func Mask(s string) string {
	if s == "" {
		return s
	}
	s = reBearer.ReplaceAllString(s, "${1}${2}"+mask)
	s = reKeyVal.ReplaceAllString(s, "${1}"+mask)
	s = reDashP.ReplaceAllString(s, "${1}"+mask)
	s = reURLCred.ReplaceAllString(s, "${1}"+mask+"@")
	s = reLongHex.ReplaceAllString(s, mask)
	s = reLongB64.ReplaceAllStringFunc(s, func(m string) string {
		// Nur, wenn es nach Schlüssel aussieht: Ziffern und Buchstaben gemischt.
		var d, l bool
		for _, c := range m {
			switch {
			case c >= '0' && c <= '9':
				d = true
			case c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z':
				l = true
			}
		}
		if d && l {
			return mask
		}
		return m
	})
	return s
}
