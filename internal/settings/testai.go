package settings

import (
	"context"
	"errors"
	"time"

	"github.com/fipni-app/fipni/internal/ai"
	"github.com/fipni-app/fipni/internal/i18n"
)

// TestAILimit is how long "Test AI connection" waits. The server may have to load
// the model first, which takes some seconds. A variable so that a test can
// shorten it.
var TestAILimit = 45 * time.Second

// testText is all that the test sends: nothing of the person's.
const testText = "Is the connection working?"

// Errors of the test.
var (
	ErrAIOff  = i18n.Err("err_ai_test_off")
	ErrAISlow = i18n.Err("err_ai_test_slow")
	// ErrAIEnding means Fipni was asked to stop before the answer came.
	ErrAIEnding = i18n.Err("err_ai_test_ending")
)

// AITest is how the test went.
type AITest struct {
	Model, Address string
	Took           time.Duration
}

// TestAI asks the model's server in use for the numbers of one short text, the
// same way a search does, and checks the answer as strictly.
func (m *Manager) TestAI(ctx context.Context) (AITest, error) {
	client := ai.New(m.Service.Settings())
	if client == nil {
		return AITest{}, ErrAIOff
	}
	ctx, stop := context.WithTimeout(ctx, TestAILimit)
	defer stop()
	defer context.AfterFunc(m.Ending(), stop)()
	start := time.Now()
	_, err := client.Query(ctx, testText)
	switch {
	case err != nil && m.Ending().Err() != nil:
		err = ErrAIEnding
	case err != nil && errors.Is(ctx.Err(), context.DeadlineExceeded):
		err = ErrAISlow
	}
	return AITest{Model: client.Name(), Address: client.Address(), Took: time.Since(start)}, err
}
