package automation

import (
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStartManualDurableRunAutoTitleTruncatesAtRuneBoundary(t *testing.T) {
	store, err := OpenStore(t.Context(), filepath.Join(t.TempDir(), "automation.db"))
	require.NoError(t, err)
	defer func() { _ = store.Close() }()

	engine, err := NewEngine(EngineOptions{
		Store:   store,
		Broker:  &fakeBrokerGrants{},
		Durable: &fakeDurableRunner{},
	})
	require.NoError(t, err)

	// 91 runes / 271 bytes: the previous byte-slice (title[:72]) cut a multibyte
	// rune in half and persisted invalid UTF-8 as Run.Title.
	prompt := "x" + strings.Repeat("日本語", 30)
	require.Greater(t, len(prompt), 72)
	require.Greater(t, utf8.RuneCountInString(prompt), 72)

	run, err := engine.StartManualDurableRun(t.Context(), ManualDurableRunRequest{
		Actor:  "alice@example.com",
		Prompt: prompt,
		Preset: "none",
	})
	require.NoError(t, err)

	assert.True(t, utf8.ValidString(run.Title), "auto-generated title must be valid UTF-8")
	assert.Equal(t, string([]rune(prompt)[:71])+"…", run.Title)
	assert.Equal(t, 72, utf8.RuneCountInString(run.Title))

	stored, err := engine.GetRun(t.Context(), run.ID)
	require.NoError(t, err)
	assert.Equal(t, run.Title, stored.Title)
	assert.True(t, utf8.ValidString(stored.Title))
}

func TestStartManualDurableRunAutoTitleKeepsShortMultibytePrompt(t *testing.T) {
	store, err := OpenStore(t.Context(), filepath.Join(t.TempDir(), "automation.db"))
	require.NoError(t, err)
	defer func() { _ = store.Close() }()

	engine, err := NewEngine(EngineOptions{
		Store:   store,
		Broker:  &fakeBrokerGrants{},
		Durable: &fakeDurableRunner{},
	})
	require.NoError(t, err)

	// Under 72 runes but over 72 bytes: must be kept verbatim, not truncated.
	prompt := strings.Repeat("調査", 20)
	require.Greater(t, len(prompt), 72)
	require.LessOrEqual(t, utf8.RuneCountInString(prompt), 72)

	run, err := engine.StartManualDurableRun(t.Context(), ManualDurableRunRequest{
		Actor:  "alice@example.com",
		Prompt: prompt,
		Preset: "none",
	})
	require.NoError(t, err)

	assert.Equal(t, prompt, run.Title)
	assert.True(t, utf8.ValidString(run.Title))
}

func TestTruncateSummaryStaysOnRuneBoundaries(t *testing.T) {
	assert.Equal(t, "", truncateSummary("ignored", 0))
	assert.Equal(t, "", truncateSummary("ignored", -1))
	assert.Equal(t, "短い見出し", truncateSummary("  短い見出し  ", 72))

	long := strings.Repeat("日本語", 30) // 90 runes, 270 bytes
	got := truncateSummary(long, 72)
	assert.True(t, utf8.ValidString(got))
	assert.Equal(t, 72, utf8.RuneCountInString(got))
	assert.Equal(t, string([]rune(long)[:71])+"…", got)
}

func TestSubmitReportPushBodyTruncatesAtRuneBoundary(t *testing.T) {
	store, err := OpenStore(t.Context(), filepath.Join(t.TempDir(), "automation.db"))
	require.NoError(t, err)
	defer func() { _ = store.Close() }()

	env := newFakeEnv()
	engine, err := NewEngine(EngineOptions{
		Store:   store,
		Broker:  &fakeBrokerGrants{},
		Durable: &fakeDurableRunner{},
		Push:    env,
	})
	require.NoError(t, err)

	require.NoError(t, store.CreateRun(t.Context(), Run{
		ID:          "run-1",
		Source:      "manual",
		RuleName:    ManualChatRuleName,
		DedupeKey:   "manual:run-1",
		Title:       "調査レポート",
		SandboxName: "run-1",
		Status:      RunStatusRunning,
	}))

	summary := strings.Repeat("日本語", 80) // 240 runes
	_, err = engine.SubmitReport(t.Context(), "run-1", SubmitReportInput{Summary: summary})
	require.NoError(t, err)

	require.NotEmpty(t, env.pushMsgs)
	last := env.pushMsgs[len(env.pushMsgs)-1]
	assert.True(t, utf8.ValidString(last.Body))
	assert.Equal(t, 200, utf8.RuneCountInString(last.Body))
	assert.Equal(t, string([]rune(summary)[:199])+"…", last.Body)
}
