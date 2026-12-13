package hybrid

// Summary is the aggregate view used by the Day30 report and the console.
type Summary struct {
	Mode                  string         `json:"mode"`
	Total                 int            `json:"total"`
	Local                 int            `json:"local"`
	Cloud                 int            `json:"cloud"`
	LocalDegraded         int            `json:"local_degraded"`
	Errors                int            `json:"errors"`
	Private               int            `json:"private"`
	PrivateLocal          int            `json:"private_local"`
	CorrectLocal          int            `json:"correct_local"`
	CorrectCloud          int            `json:"correct_cloud"`
	CorrectTotal          int            `json:"correct_total"`
	Escalations           map[string]int `json:"escalations"`
	Fallbacks             map[string]int `json:"fallbacks"`
	CloudCalls            int            `json:"cloud_calls"`
	CloudPromptTokens     int            `json:"cloud_prompt_tokens"`
	CloudCompletion       int            `json:"cloud_completion_tokens"`
	CloudCostUSD          float64        `json:"cloud_cost_usd"`
	LocalPromptTokens     int            `json:"local_prompt_tokens"`
	LocalCompletion       int            `json:"local_completion_tokens"`
	LocalTimeMS           int64          `json:"local_time_ms"`
	JudgeTimeMS           int64          `json:"judge_time_ms"`
	CloudTimeMS           int64          `json:"cloud_time_ms"`
	RequestBytes          int64          `json:"request_bytes"`
	LocalRequestBytesKept int64          `json:"local_request_bytes_kept"`
	LocalBytesKept        int64          `json:"local_bytes_kept"`
	CloudBytesSent        int64          `json:"cloud_bytes_sent"`
	PIIInCloud            int            `json:"pii_in_cloud"`
	DurationMS            int64          `json:"duration_ms"`
}

// Summarize folds per-request results into the report summary.
func Summarize(mode string, results []Result) Summary {
	s := Summary{
		Mode:        mode,
		Total:       len(results),
		Escalations: map[string]int{},
		Fallbacks:   map[string]int{},
	}
	for _, r := range results {
		s.RequestBytes += int64(r.RequestBytes)
		s.LocalTimeMS += r.Local.ElapsedMS
		s.LocalPromptTokens += r.Local.PromptTokens
		s.LocalCompletion += r.Local.CompletionTokens
		s.JudgeTimeMS += r.JudgeTimeMS
		if r.Private {
			s.Private++
		}
		if len(r.CloudPII) > 0 {
			s.PIIInCloud++
		}
		if r.Cloud != nil {
			s.CloudCalls++
			s.CloudTimeMS += r.Cloud.ElapsedMS
			s.CloudPromptTokens += r.Cloud.PromptTokens
			s.CloudCompletion += r.Cloud.CompletionTokens
			s.CloudCostUSD += r.Cloud.CostUSD
		}
		s.CloudBytesSent += int64(r.CloudBytes)

		switch r.Route {
		case "local":
			s.Local++
			if r.Correct {
				s.CorrectLocal++
			}
			s.LocalRequestBytesKept += int64(r.RequestBytes)
			s.LocalBytesKept += int64(r.RequestBytes + len(r.Final))
		case "local_degraded":
			s.LocalDegraded++
			if r.Correct {
				s.CorrectLocal++
			}
			s.LocalRequestBytesKept += int64(r.RequestBytes)
			s.LocalBytesKept += int64(r.RequestBytes + len(r.Final))
			s.Fallbacks[r.Reason]++
		case "cloud":
			s.Cloud++
			if r.Correct {
				s.CorrectCloud++
			}
			s.Escalations[r.Reason]++
		default:
			s.Errors++
		}
		if r.Correct {
			s.CorrectTotal++
		}
		if r.Private && (r.Route == "local" || r.Route == "local_degraded") {
			s.PrivateLocal++
		}
	}
	return s
}
