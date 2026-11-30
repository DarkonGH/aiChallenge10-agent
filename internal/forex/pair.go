package forex

import (
	"fmt"
	"strings"
)

// ParsePair разбирает пару вида USD/RUB. Регистр приводится к верхнему,
// пробелы вокруг частей отбрасываются.
func ParsePair(value string) (string, string, error) {
	parts := strings.Split(strings.TrimSpace(value), "/")
	if len(parts) != 2 {
		return "", "", fmt.Errorf("ожидается пара вида USD/RUB, получено %q", value)
	}
	base := strings.ToUpper(strings.TrimSpace(parts[0]))
	quote := strings.ToUpper(strings.TrimSpace(parts[1]))
	if len(base) < 2 || len(quote) < 2 {
		return "", "", fmt.Errorf("ожидается пара вида USD/RUB, получено %q", value)
	}
	return base, quote, nil
}
