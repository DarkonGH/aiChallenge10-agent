// Package hybrid implements a local-first router: a request always starts on
// the local model, passes a set of checks, and only then may be escalated to a
// cloud model. The policy is code, not a prompt: privacy, offline mode, context
// fit and the escalation decision live here.
package hybrid

// Kind is the benchmark label of a request. The router does not trust it for
// routing; it only uses the text and the private flag. Kind is kept for
// reporting and for the confusion matrix against the policy's own analysis.
type Kind string

const (
	KindSimple  Kind = "simple"
	KindComplex Kind = "complex"
	KindPrivate Kind = "private"
	KindLong    Kind = "long"
)

// Contract is the machine-checkable part of the task: what the answer must
// contain, which JSON fields it must expose, or which number it must produce.
// Expected values live separately and are used only for scoring, never for
// routing.
type Contract struct {
	Type      string   `json:"type"` // numeric, contains, json, regex, text
	Number    *float64 `json:"number,omitempty"`
	Tolerance float64  `json:"tolerance,omitempty"`
	Contains  []string `json:"contains,omitempty"`
	Forbidden []string `json:"forbidden,omitempty"`
	Fields    []string `json:"fields,omitempty"`
	Pattern   string   `json:"pattern,omitempty"`
	MinWords  int      `json:"min_words,omitempty"`
	MaxWords  int      `json:"max_words,omitempty"`
}

// Request is one benchmark task.
type Request struct {
	ID       string   `json:"id"`
	Kind     Kind     `json:"kind"`
	Private  bool     `json:"private,omitempty"`
	Prompt   string   `json:"prompt"`
	Question string   `json:"question,omitempty"` // short question for the judge; defaults to Prompt
	Rubric   string   `json:"rubric,omitempty"`
	Contract Contract `json:"contract"`

	Expected          []string `json:"expected,omitempty"`
	ExpectedNumber    *float64 `json:"expected_number,omitempty"`
	ExpectedTolerance float64  `json:"expected_tolerance,omitempty"`
}

// Attempt is one model call with its measured cost and latency.
type Attempt struct {
	Source           string  `json:"source"` // local, local_alt, cloud, judge
	Model            string  `json:"model"`
	Answer           string  `json:"answer,omitempty"`
	PromptTokens     int     `json:"prompt_tokens,omitempty"`
	CompletionTokens int     `json:"completion_tokens,omitempty"`
	ElapsedMS        int64   `json:"elapsed_ms"`
	TTFBMS           int64   `json:"ttfb_ms,omitempty"`
	TokPerSec        float64 `json:"tok_per_sec,omitempty"`
	CostUSD          float64 `json:"cost_usd,omitempty"`
	Error            string  `json:"error,omitempty"`
}

// JudgeResult is the local verifier's verdict.
type JudgeResult struct {
	Verdict string   `json:"verdict"`
	Score   float64  `json:"score"`
	Reasons []string `json:"reasons"`
}

// Checks records every gate that ran on the local answer. Nil Consistency
// means the check was not applicable (simple, long, private or offline).
type Checks struct {
	Format           bool     `json:"format"`
	Contract         bool     `json:"contract"`
	Consistency      *bool    `json:"consistency,omitempty"`
	ConsistencyScore float64  `json:"consistency_score,omitempty"`
	Judge            bool     `json:"judge"`
	JudgeRan         bool     `json:"judge_ran,omitempty"`
	JudgeScore       float64  `json:"judge_score,omitempty"`
	JudgeReasons     []string `json:"judge_reasons,omitempty"`
	Reasons          []string `json:"reasons,omitempty"`
}

// Passed reports whether every applicable gate accepted the answer.
func (c Checks) Passed() bool {
	if !c.Format || !c.Contract || !c.Judge {
		return false
	}
	if c.Consistency != nil && !*c.Consistency {
		return false
	}
	return true
}

// Analysis is the policy's view of a request.
type Analysis struct {
	Private     bool     `json:"private"`
	PIIDetected bool     `json:"pii_detected,omitempty"`
	PIIKinds    []string `json:"pii_kinds,omitempty"`
	Complex     bool     `json:"complex"`
	Long        bool     `json:"long"`
	Tokens      int      `json:"tokens"`
}

// Result is one processed request.
type Result struct {
	ID           string   `json:"id"`
	Kind         Kind     `json:"kind"`
	Private      bool     `json:"private"`
	Prompt       string   `json:"prompt"`
	Analysis     Analysis `json:"analysis"`
	Local        Attempt  `json:"local"`
	Second       *Attempt `json:"second,omitempty"`
	Repair       *Attempt `json:"repair,omitempty"`
	Cloud        *Attempt `json:"cloud,omitempty"`
	JudgeTimeMS  int64    `json:"judge_time_ms,omitempty"`
	Checks       Checks   `json:"checks"`
	CloudChecks  *Checks  `json:"cloud_checks,omitempty"`
	Final        string   `json:"final_answer,omitempty"`
	Route        string   `json:"route"` // local, local_degraded, cloud, error
	Reason       string   `json:"reason,omitempty"`
	Correct      bool     `json:"correct"`
	LocalCorrect bool     `json:"local_correct"`
	CostUSD      float64  `json:"cost_usd"`
	RequestBytes int      `json:"request_bytes"`
	CloudBytes   int      `json:"cloud_bytes,omitempty"`
	CloudPII     []string `json:"cloud_pii,omitempty"`
	Error        string   `json:"error,omitempty"`
}
