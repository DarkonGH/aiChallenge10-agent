package rag

import (
	"context"
	"strings"
	"testing"

	"github.com/DarkonGH/aiChallenge10-agent/internal/llm"
)

type fakeStructuredChat struct {
	responses   []string
	doneReasons []string
	calls       int
	opts        []llm.OllamaOptions
}

func (f *fakeStructuredChat) Configured() bool { return true }

func (f *fakeStructuredChat) Chat(_ context.Context, _ string, _ []llm.Message, opts llm.OllamaOptions) (*llm.OllamaResponse, error) {
	if opts.Format == nil {
		panic("format schema not passed")
	}
	content := ""
	if f.calls < len(f.responses) {
		content = f.responses[f.calls]
	}
	doneReason := "stop"
	if f.calls < len(f.doneReasons) && f.doneReasons[f.calls] != "" {
		doneReason = f.doneReasons[f.calls]
	}
	f.opts = append(f.opts, opts)
	f.calls++
	return &llm.OllamaResponse{
		Content:         content,
		DoneReason:      doneReason,
		PromptEvalCount: 100,
		EvalCount:       20,
	}, nil
}

func testHits() []Hit {
	return []Hit{{
		ChunkID: "c1",
		Doc:     "accumul.pdf",
		Source:  "accumul.pdf",
		Section: "8. Проблемы хранения",
		Page:    12,
		Text:    "Глубокий переразряд вызывает сульфатацию пластин и потерю емкости.",
	}}
}

func TestStructuredAnswererRetriesAfterBadCitation(t *testing.T) {
	fake := &fakeStructuredChat{responses: []string{
		`{"refused":false,"answer":"Переразряд опасен [1].","citations":[{"marker":1,"chunk_id":"c1","quote":"выдуманная цитата"}]}`,
		`{"refused":false,"answer":"Переразряд вызывает сульфатацию пластин [1].","citations":[{"marker":1,"chunk_id":"c1","quote":"переразряд вызывает сульфатацию пластин"}]}`,
	}}
	a := &StructuredAnswerer{Client: fake, Model: "qwen2.5:7b", NumCtx: 4096, MaxRetries: 2}
	res, err := a.AnswerHits(context.Background(), "Чем опасен переразряд?", testHits())
	if err != nil {
		t.Fatal(err)
	}
	if !res.SchemaOK || res.Attempts != 2 || res.Retries != 1 || res.NumCalls != 2 {
		t.Fatalf("result = %#v", res)
	}
	if res.Refused {
		t.Fatal("unexpected refusal")
	}
	if !strings.Contains(res.Text, "Источники и цитаты:") || !strings.Contains(res.Text, "[1]") {
		t.Fatalf("citation block missing:\n%s", res.Text)
	}
	if len(res.Quotes) != 1 || res.Quotes[0].ChunkID != "c1" {
		t.Fatalf("quotes = %#v", res.Quotes)
	}
}

func TestStructuredAnswererRaisesBudgetAfterLengthStop(t *testing.T) {
	fake := &fakeStructuredChat{
		responses: []string{
			`{"refused":false,"answer":"Ответ [1].","citations":[{"marker":1,"chunk_id":"c1","quote":"нет"}]}`,
			`{"refused":false,"answer":"Переразряд вызывает сульфатацию пластин [1].","citations":[{"marker":1,"chunk_id":"c1","quote":"переразряд вызывает сульфатацию пластин"}]}`,
		},
		doneReasons: []string{"length", "stop"},
	}
	a := &StructuredAnswerer{Client: fake, Model: "qwen2.5:7b", NumCtx: 4096, MaxRetries: 2}
	res, err := a.AnswerHits(context.Background(), "Чем опасен переразряд?", testHits())
	if err != nil {
		t.Fatal(err)
	}
	if !res.SchemaOK || res.Retries != 1 {
		t.Fatalf("result = %#v", res)
	}
	if len(fake.opts) != 2 {
		t.Fatalf("calls = %d", len(fake.opts))
	}
	if fake.opts[0].NumPredict != 768 || fake.opts[1].NumPredict != 1024 {
		t.Fatalf("num_predict sequence = %d, %d", fake.opts[0].NumPredict, fake.opts[1].NumPredict)
	}
}

func TestStructuredAnswererAcceptsRefusal(t *testing.T) {
	fake := &fakeStructuredChat{responses: []string{
		`{"refused":true,"answer":"Не знаю. В документах нет ответа.","citations":[]}`,
	}}
	a := &StructuredAnswerer{Client: fake, Model: "qwen2.5:7b", MaxRetries: 2}
	res, err := a.AnswerHits(context.Background(), "Какой срок гарантии Tudor?", testHits())
	if err != nil {
		t.Fatal(err)
	}
	if !res.SchemaOK || !res.Refused || res.Text != RefusalText {
		t.Fatalf("result = %#v", res)
	}
	if len(res.Quotes) != 0 || len(res.Citations) != 0 {
		t.Fatalf("refusal must not carry citations: %#v", res)
	}
}

func TestStructuredAnswererFailsAfterRetries(t *testing.T) {
	fake := &fakeStructuredChat{responses: []string{
		`{"refused":false,"answer":"Ответ [1].","citations":[{"marker":1,"chunk_id":"c1","quote":"нет такой цитаты"}]}`,
		`{"refused":false,"answer":"Ответ [1].","citations":[{"marker":1,"chunk_id":"c1","quote":"нет такой цитаты"}]}`,
		`{"refused":false,"answer":"Ответ [1].","citations":[{"marker":1,"chunk_id":"c1","quote":"нет такой цитаты"}]}`,
	}}
	a := &StructuredAnswerer{Client: fake, Model: "qwen2.5:7b", MaxRetries: 2}
	res, err := a.AnswerHits(context.Background(), "Вопрос?", testHits())
	if err != nil {
		t.Fatal(err)
	}
	if res.SchemaOK || !res.Refused || res.Retries != 2 || !strings.Contains(res.Error, "дословной") {
		t.Fatalf("result = %#v", res)
	}
}
