package main

import "testing"

func TestRagConfigValidate(t *testing.T) {
	valid := ragConfigState{Mode: "filter", MinScore: 0.63, TopKBefore: 50, TopKAfter: 5}
	if err := valid.validate(); err != nil {
		t.Fatalf("valid config rejected: %v", err)
	}

	cases := []struct {
		name string
		cfg  ragConfigState
	}{
		{"bad mode", ragConfigState{Mode: "semantic", MinScore: 0.63, TopKBefore: 20, TopKAfter: 5}},
		{"zero score", ragConfigState{Mode: "filter", MinScore: 0, TopKBefore: 20, TopKAfter: 5}},
		{"score above one", ragConfigState{Mode: "filter", MinScore: 1.1, TopKBefore: 20, TopKAfter: 5}},
		{"zero before", ragConfigState{Mode: "filter", MinScore: 0.63, TopKBefore: 0, TopKAfter: 5}},
		{"after above before", ragConfigState{Mode: "filter", MinScore: 0.63, TopKBefore: 5, TopKAfter: 6}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.cfg.validate(); err == nil {
				t.Fatalf("config accepted: %+v", tc.cfg)
			}
		})
	}
}
