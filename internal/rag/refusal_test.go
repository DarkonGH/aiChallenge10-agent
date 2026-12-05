package rag

import "testing"

func TestIsRefusalAnswer(t *testing.T) {
	tests := []struct {
		text string
		want bool
	}{
		{"Не знаю. Уточните вопрос.", true},
		{"В документах нет значения для плотности 1,25 г/см³.", true},
		{"Денис, в документах срока гарантии на Tudor нет.", true},
		{"В документе указано, что существует три разновидности.", false},
		{"Глубокий разряд уменьшает ёмкость.", false},
		{"Нет, это не так.", true},
	}
	for _, tc := range tests {
		if got := IsRefusalAnswer(tc.text); got != tc.want {
			t.Errorf("IsRefusalAnswer(%q) = %v, want %v", tc.text, got, tc.want)
		}
	}
}
