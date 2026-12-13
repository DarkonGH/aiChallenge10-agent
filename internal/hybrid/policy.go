package hybrid

import (
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/DarkonGH/aiChallenge10-agent/internal/tokens"
)

// Policy is the routing rule. It is intentionally independent of any prompt:
// the same request text always produces the same plan.
type Policy struct {
	LocalCtx             int
	Reserve              int
	ConsistencyThreshold float64
	Offline              bool
}

// DefaultPolicy returns the configuration used by Day30: a 2048-token local
// window, 400 tokens reserved for the system prompt and the answer, and a
// consistency threshold of 0.7.
func DefaultPolicy() Policy {
	return Policy{LocalCtx: 2048, Reserve: 400, ConsistencyThreshold: 0.7}
}

// Analyze classifies a request without calling any model.
func (p Policy) Analyze(req Request) Analysis {
	kinds, pii := DetectPII(req.Prompt)
	estimate := tokens.EstimateTokens(req.Prompt) + 40
	long := p.LocalCtx > 0 && estimate > p.LocalCtx-p.Reserve
	complex := req.Kind == KindComplex || LooksComplex(req.Prompt)
	if long {
		// A long document is always worth the full context; do not double it
		// with a self-consistency sample that would also be truncated.
		complex = true
	}
	return Analysis{
		Private:     req.Private || pii,
		PIIDetected: pii,
		PIIKinds:    kinds,
		Complex:     complex,
		Long:        long,
		Tokens:      estimate,
	}
}

var complexMarkers = []string{
	"сравни", "сравните", "почему", "докажи", "обоснуй", "план", "спланируй",
	"бюджет", "тариф", "найди ошибку", "баг", "противоречие", "логическ",
	"рассчитай", "оцени", "выбери", "лучше", "шаг за шагом", "условия",
	"приведи", "аргумент", "стратег", "оптимиз",
}

// LooksComplex is a deterministic heuristic: either the prompt is long, asks
// several questions, or uses a marker that usually implies multi-step work.
func LooksComplex(prompt string) bool {
	lower := strings.ToLower(prompt)
	if utf8.RuneCountInString(prompt) > 400 {
		return true
	}
	if strings.Count(prompt, "?") > 1 {
		return true
	}
	for _, m := range complexMarkers {
		if strings.Contains(lower, m) {
			return true
		}
	}
	return false
}

var piiPatterns = []struct {
	kind string
	re   *regexp.Regexp
}{
	{"email", regexp.MustCompile(`(?i)[a-z0-9._%+\-]+@[a-z0-9.\-]+\.[a-z]{2,}`)},
	{"phone", regexp.MustCompile(`(?:\+7|8)[\s\-()]*\d{3}[\s\-()]*\d{3}[\s\-]*\d{2}[\s\-]*\d{2}`)},
	{"passport", regexp.MustCompile(`\b\d{2}\s?\d{2}\s?\d{6}\b`)},
	{"card", regexp.MustCompile(`\b(?:\d[ \-]*?){13,19}\b`)},
	{"api_key", regexp.MustCompile(`(?i)\b(?:sk|pk|api)[-_][a-z0-9\-_]{8,}`)},
}

var piiWords = []string{
	"зарплат", "оклад", "преми", "диагноз", "паспорт", "полис", "снилс",
	"конфиденциальн", "секрет", "пароль", "медицин", "банковск", "номер карты",
}

// DetectPII returns the matched categories and whether anything was found.
// The categories are safe to log; the values themselves are never returned.
func DetectPII(text string) ([]string, bool) {
	seen := map[string]bool{}
	var kinds []string
	for _, p := range piiPatterns {
		if p.re.MatchString(text) && !seen[p.kind] {
			seen[p.kind] = true
			kinds = append(kinds, p.kind)
		}
	}
	lower := strings.ToLower(text)
	for _, w := range piiWords {
		if strings.Contains(lower, w) && !seen["keyword:"+w] {
			seen["keyword:"+w] = true
			kinds = append(kinds, "keyword:"+w)
		}
	}
	return kinds, len(kinds) > 0
}
