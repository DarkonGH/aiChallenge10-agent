package hybrid

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

var (
	numberRE = regexp.MustCompile(`-?\d[\d\s]*(?:[.,]\d+)?`)
	wordRE   = regexp.MustCompile(`[\p{L}\p{N}]+`)
)

// ValidateFormat checks properties that every answer must have, independent of
// the task: non-empty text, no refusal, no obvious truncation.
func ValidateFormat(answer string) error {
	a := strings.TrimSpace(answer)
	if a == "" {
		return fmt.Errorf("пустой ответ")
	}
	lower := strings.ToLower(a)
	for _, p := range []string{
		"не знаю", "не могу ответить", "нет информации", "не удалось получить",
		"как языковая модель", "i don't know", "i cannot answer",
	} {
		if strings.HasPrefix(lower, p) {
			return fmt.Errorf("модель отказалась отвечать (%q)", p)
		}
	}
	if len([]rune(a)) > 20000 {
		return fmt.Errorf("ответ длиннее 20000 символов")
	}
	return nil
}

// ValidateContract checks the task contract. It never looks at Expected.
func ValidateContract(answer string, c Contract) error {
	a := normalize(answer)
	switch strings.ToLower(strings.TrimSpace(c.Type)) {
	case "", "text":
		if c.MinWords > 0 && len(words(a)) < c.MinWords {
			return fmt.Errorf("слов %d, нужно минимум %d", len(words(a)), c.MinWords)
		}
		if c.MaxWords > 0 && len(words(a)) > c.MaxWords {
			return fmt.Errorf("слов %d, максимум %d", len(words(a)), c.MaxWords)
		}
	case "numeric":
		if c.Number == nil {
			if len(extractNumbers(answer)) == 0 {
				return fmt.Errorf("в ответе нет числа")
			}
			break
		}
		if !hasNumber(answer, *c.Number, c.Tolerance) {
			return fmt.Errorf("нет числа %.4f (допуск %.4f)", *c.Number, tolerance(c.Tolerance))
		}
	case "contains":
		for _, want := range c.Contains {
			if !containsText(answer, want) {
				return fmt.Errorf("нет обязательного фрагмента %q", want)
			}
		}
	case "json":
		payload, err := parseJSONObject(answer)
		if err != nil {
			return err
		}
		for _, field := range c.Fields {
			v, ok := payload[field]
			if !ok || v == nil || strings.TrimSpace(fmt.Sprint(v)) == "" {
				return fmt.Errorf("в JSON нет поля %q", field)
			}
		}
	case "regex":
		re, err := regexp.Compile(c.Pattern)
		if err != nil {
			return fmt.Errorf("плохой шаблон контракта: %v", err)
		}
		if !re.MatchString(answer) {
			return fmt.Errorf("ответ не соответствует шаблону %q", c.Pattern)
		}
	default:
		return fmt.Errorf("неизвестный тип контракта %q", c.Type)
	}
	for _, bad := range c.Forbidden {
		if containsText(answer, bad) {
			return fmt.Errorf("запрещённый фрагмент %q", bad)
		}
	}
	return nil
}

// ScoreAnswer is the benchmark metric. It uses Expected, which the router never
// sees. The judge's confusion matrix is computed against this function.
func ScoreAnswer(req Request, answer string) bool {
	if req.ExpectedNumber != nil {
		return hasNumber(answer, *req.ExpectedNumber, req.ExpectedTolerance)
	}
	if len(req.Expected) > 0 {
		for _, want := range req.Expected {
			if !containsText(answer, want) {
				return false
			}
		}
		return true
	}
	return ValidateContract(answer, req.Contract) == nil
}

func parseJSONObject(answer string) (map[string]any, error) {
	a := strings.TrimSpace(answer)
	a = strings.TrimPrefix(a, "```json")
	a = strings.TrimPrefix(a, "```")
	a = strings.TrimSuffix(a, "```")
	a = strings.TrimSpace(a)
	var payload map[string]any
	if err := json.Unmarshal([]byte(a), &payload); err != nil {
		return nil, fmt.Errorf("ответ не JSON-объект: %v", err)
	}
	return payload, nil
}

func normalize(s string) string {
	s = strings.ToLower(s)
	s = strings.ReplaceAll(s, "ё", "е")
	return strings.Join(strings.Fields(s), " ")
}

func compact(s string) string {
	var b strings.Builder
	for _, r := range normalize(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '.' || r == ',' || r == '-' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func containsText(answer, want string) bool {
	if want == "" {
		return true
	}
	if strings.Contains(normalize(answer), normalize(want)) {
		return true
	}
	return strings.Contains(compact(answer), compact(want))
}

func words(s string) []string {
	return wordRE.FindAllString(normalize(s), -1)
}

func extractNumbers(s string) []float64 {
	matches := numberRE.FindAllString(s, -1)
	out := make([]float64, 0, len(matches))
	for _, m := range matches {
		m = strings.ReplaceAll(strings.TrimSpace(m), " ", "")
		m = strings.ReplaceAll(m, ",", ".")
		if v, err := strconv.ParseFloat(m, 64); err == nil {
			out = append(out, v)
		}
	}
	return out
}

func hasNumber(s string, want, tol float64) bool {
	t := tolerance(tol)
	for _, got := range extractNumbers(s) {
		if math.Abs(got-want) <= t {
			return true
		}
	}
	return false
}

func tolerance(v float64) float64 {
	if v > 0 {
		return v
	}
	return 0.001
}

// ConsistencyScore compares two answers from the same local model with
// different seeds. Numbers must agree; the word sets must overlap.
func ConsistencyScore(first, second string) (float64, bool) {
	a, b := normalize(first), normalize(second)
	if a == "" || b == "" {
		return 0, false
	}
	na, nb := extractNumbers(first), extractNumbers(second)
	if len(na) > 0 && len(nb) > 0 && !sameNumberSets(na, nb) {
		return 0, false
	}
	wa := wordSet(a)
	wb := wordSet(b)
	if len(wa) == 0 || len(wb) == 0 {
		return 0, a == b
	}
	inter := 0
	for w := range wa {
		if wb[w] {
			inter++
		}
	}
	union := len(wa) + len(wb) - inter
	if union == 0 {
		return 1, true
	}
	return float64(inter) / float64(union), true
}

func sameNumberSets(a, b []float64) bool {
	sa, sb := distinct(a), distinct(b)
	if len(sa) != len(sb) {
		return false
	}
	for v := range sa {
		if !sb[v] {
			return false
		}
	}
	return true
}

func distinct(in []float64) map[float64]bool {
	m := map[float64]bool{}
	for _, v := range in {
		m[math.Round(v*1000)/1000] = true
	}
	return m
}

func wordSet(s string) map[string]bool {
	m := map[string]bool{}
	for _, w := range words(s) {
		if len([]rune(w)) > 3 {
			m[w] = true
		}
	}
	return m
}
