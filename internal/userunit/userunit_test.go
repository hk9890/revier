package userunit_test

import (
	"context"
	"errors"
	"testing"

	"github.com/hk9890/revier/internal/testenv"
	"github.com/hk9890/revier/internal/userunit"
)

// What the detached start returns is Start's.
func TestAFailedDetachedStartIsStartsError(t *testing.T) {
	testenv.NoTools(t)
	failed := errors.New("no room")
	if err := userunit.Start(t.Context(), userunit.Unit{Name: "revier-x"}, []string{"/bin/prog"}, func(context.Context) error { return failed }); !errors.Is(err, failed) {
		t.Errorf("Start = %v, want %v", err, failed)
	}
}
