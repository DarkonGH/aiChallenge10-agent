package rag

import "testing"

func TestWeakContext(t *testing.T) {
	tests := []struct {
		name string
		hits []Hit
		min  float64
		want bool
	}{
		{"empty", nil, 0.60, true},
		{"strong vector", []Hit{{Score: 0.62}}, 0.60, false},
		{"weak vector", []Hit{{Score: 0.59}}, 0.60, true},
		{"weak vector with strong lexical", []Hit{{Score: 0.30, LexicalScore: 6}}, 0.60, false},
		{"weak vector with weak lexical", []Hit{{Score: 0.30, LexicalScore: 4}}, 0.60, true},
		{"hybrid strong vector", []Hit{{Score: 0.02, VectorScore: 0.61}}, 0.60, false},
		{"hybrid weak vector", []Hit{{Score: 0.02, VectorScore: 0.50}}, 0.60, true},
		{"disabled", []Hit{{Score: 0.01}}, 0, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := WeakContext(tc.hits, tc.min); got != tc.want {
				t.Fatalf("WeakContext(%+v, %.2f) = %v, want %v", tc.hits, tc.min, got, tc.want)
			}
		})
	}
}
