package hc_test

import (
	"testing"

	"github.com/hk9890/revier/internal/adapter/hc"
	"github.com/hk9890/revier/pkg/revier"
)

// hc runs programs and draws nothing, so it is a runtime and no view.
func TestHcIsARuntimeAndNoView(t *testing.T) {
	var rt revier.Runtime = &hc.Host{}
	if _, ok := rt.(revier.View); ok {
		t.Error("the hc runtime is a view")
	}
	if _, ok := rt.(revier.Closer); !ok {
		t.Error("the hc runtime cannot close a workspace")
	}
}
