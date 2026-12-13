package hybrid

import (
	"context"
	"fmt"
	"strings"
)

// Runner executes the local-first policy. It is sequential: one request owns
// the local model and the judge, which keeps latency measurements clean and
// makes the cloud circuit breaker deterministic.
type Runner struct {
	Policy         Policy
	Local          Generator
	Consistency    Generator
	Cloud          Generator
	Judge          Judge
	JudgeThreshold float64
	Offline        bool

	cloudDown bool
	cloudErr  string
}

// NewRunner returns a runner with the Day30 defaults.
func NewRunner(local, consistency, cloud Generator, judge Judge) *Runner {
	return &Runner{
		Policy:         DefaultPolicy(),
		Local:          local,
		Consistency:    consistency,
		Cloud:          cloud,
		Judge:          judge,
		JudgeThreshold: 0.75,
	}
}

// CloudDown reports whether the circuit breaker has opened.
func (r *Runner) CloudDown() bool { return r.cloudDown }

// CloudError is the first cloud failure, kept for the report.
func (r *Runner) CloudError() string { return r.cloudErr }

// ResetCloud closes the circuit breaker so an interactive user can retry the
// cloud after fixing credentials, the endpoint or the model id.
func (r *Runner) ResetCloud() {
	r.cloudDown = false
	r.cloudErr = ""
}

// Run processes one request and never returns an error: every failure becomes
// a result with a route and a reason. The caller decides what to print.
func (r *Runner) Run(ctx context.Context, req Request) Result {
	analysis := r.Policy.Analyze(req)
	res := Result{
		ID:           req.ID,
		Kind:         req.Kind,
		Private:      analysis.Private,
		Prompt:       req.Prompt,
		Analysis:     analysis,
		RequestBytes: len(req.Prompt),
		Route:        "error",
	}

	local, localErr := r.Local.Generate(ctx, req.Prompt)
	res.Local = local
	checks := r.check(ctx, req, analysis, local, localErr, &res)

	// A private request never crosses the network. One local repair attempt is
	// the only recovery path; after that the answer is returned as degraded.
	if analysis.Private && !checks.Passed() && localErr == nil {
		repair, repairErr := r.Local.Generate(ctx, repairPrompt(req, local.Answer, checks))
		res.Repair = &repair
		if repairErr == nil {
			repaired := r.check(ctx, req, analysis, repair, nil, &res)
			if repaired.Passed() {
				checks = repaired
				local = repair
				res.Local = repair
			} else {
				checks.Reasons = append(checks.Reasons, repaired.Reasons...)
			}
		}
	}

	res.Checks = checks
	res.LocalCorrect = localErr == nil && ScoreAnswer(req, local.Answer)
	if checks.Passed() {
		res.Route = "local"
		res.Reason = "ok"
		res.Final = local.Answer
		res.Correct = localErr == nil && ScoreAnswer(req, res.Final)
		return res
	}

	reason := primaryReason(checks, analysis)
	switch {
	case analysis.Private:
		res.Route = "local_degraded"
		res.Reason = "private_" + reason
		res.Final = local.Answer
		res.Correct = localErr == nil && ScoreAnswer(req, res.Final)
		return res
	case r.Offline:
		res.Route = "local_degraded"
		res.Reason = "offline_" + reason
		res.Final = local.Answer
		res.Correct = localErr == nil && ScoreAnswer(req, res.Final)
		return res
	case r.cloudDown || r.Cloud == nil:
		res.Route = "local_degraded"
		res.Reason = "cloud_unavailable"
		res.Final = local.Answer
		res.Correct = localErr == nil && ScoreAnswer(req, res.Final)
		return res
	}

	cloud, cloudErr := r.Cloud.Generate(ctx, req.Prompt)
	res.Cloud = &cloud
	res.CostUSD = cloud.CostUSD
	res.CloudBytes = len(defaultSystem) + len(req.Prompt)
	if kinds, pii := DetectPII(req.Prompt); pii {
		res.CloudPII = kinds
	}
	if cloudErr != nil {
		r.cloudDown = true
		r.cloudErr = cloudErr.Error()
		res.Route = "local_degraded"
		res.Reason = "cloud_unavailable"
		res.Final = local.Answer
		res.Correct = localErr == nil && ScoreAnswer(req, res.Final)
		return res
	}

	// The cloud answer is trusted on quality, but its format and contract are
	// still recorded: a provider-side truncation must show up in the report.
	cc := checkAnswer(req.Contract, cloud.Answer)
	res.CloudChecks = &cc
	res.Route = "cloud"
	res.Reason = reason
	res.Final = cloud.Answer
	res.Correct = ScoreAnswer(req, res.Final)
	return res
}

// check runs format, contract, consistency and judge on one local answer.
func (r *Runner) check(ctx context.Context, req Request, analysis Analysis, attempt Attempt, genErr error, res *Result) Checks {
	c := Checks{}
	if genErr != nil || attempt.Answer == "" {
		c.Reasons = append(c.Reasons, "локальный вызов не удался")
		return c
	}
	c.Format = true
	if err := ValidateFormat(attempt.Answer); err != nil {
		c.Format = false
		c.Reasons = append(c.Reasons, "формат: "+err.Error())
	}
	c.Contract = true
	if err := ValidateContract(attempt.Answer, req.Contract); err != nil {
		c.Contract = false
		c.Reasons = append(c.Reasons, "контракт: "+err.Error())
	}
	if !c.Format || !c.Contract {
		return c
	}

	if analysis.Complex && !analysis.Long && !analysis.Private && r.Consistency != nil {
		second, err := r.Consistency.Generate(ctx, req.Prompt)
		res.Second = &second
		if err != nil {
			ok := false
			c.Consistency = &ok
			c.Reasons = append(c.Reasons, "self-consistency: второй прогон не удался")
		} else {
			score, ok := ConsistencyScore(attempt.Answer, second.Answer)
			c.ConsistencyScore = score
			if !ok || score < r.Policy.ConsistencyThreshold {
				ok = false
				c.Reasons = append(c.Reasons, fmt.Sprintf("self-consistency: %.2f < %.2f", score, r.Policy.ConsistencyThreshold))
			}
			c.Consistency = &ok
		}
		if c.Consistency != nil && !*c.Consistency {
			return c
		}
	}

	if r.Judge == nil {
		c.Reasons = append(c.Reasons, "судья не настроен")
		return c
	}
	c.JudgeRan = true
	verdict, elapsed, err := r.Judge.Review(ctx, req, attempt.Answer)
	res.JudgeTimeMS = elapsed.Milliseconds()
	if err != nil {
		c.Reasons = append(c.Reasons, "судья: "+err.Error())
		return c
	}
	c.JudgeScore = verdict.Score
	c.JudgeReasons = verdict.Reasons
	c.Judge = verdict.Verdict == "pass" && verdict.Score >= r.JudgeThreshold
	if !c.Judge {
		msg := fmt.Sprintf("судья: fail, score %.2f", verdict.Score)
		if len(verdict.Reasons) > 0 {
			msg += " (" + strings.Join(verdict.Reasons, "; ") + ")"
		}
		c.Reasons = append(c.Reasons, msg)
	}
	return c
}

func checkAnswer(contract Contract, answer string) Checks {
	c := Checks{}
	c.Format = ValidateFormat(answer) == nil
	c.Contract = ValidateContract(answer, contract) == nil
	if !c.Format {
		c.Reasons = append(c.Reasons, "формат")
	}
	if !c.Contract {
		c.Reasons = append(c.Reasons, "контракт")
	}
	return c
}

func primaryReason(c Checks, a Analysis) string {
	switch {
	case !c.Format:
		return "format"
	case !c.Contract:
		if a.Long {
			return "context_overflow"
		}
		return "contract"
	case c.Consistency != nil && !*c.Consistency:
		return "inconsistent"
	case !c.Judge:
		return "judge"
	default:
		return "unknown"
	}
}

func repairPrompt(req Request, answer string, c Checks) string {
	reasons := strings.Join(c.Reasons, "; ")
	if reasons == "" {
		reasons = "ответ не прошёл проверку"
	}
	return "Исправь предыдущий ответ. Не добавляй новых фактов, которых нет в задаче.\n\n" +
		"ЗАДАЧА:\n" + req.Prompt + "\n\nПРЕДЫДУЩИЙ ОТВЕТ:\n" + answer +
		"\n\nЧТО НЕ ТАК:\n" + reasons + "\n\nДай полный исправленный ответ."
}
