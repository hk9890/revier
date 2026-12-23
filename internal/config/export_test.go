package config

import (
	"errors"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/pkg/revier"
)

// Validate is every structural rule at once: the project-wide ones and every
// target's, joined. It answers "is this project whole", of a project that is
// not yet prepared.
func Validate(p revier.Project) error {
	errs := []error{validateProject(p)}
	return errors.Join(append(errs, validateTargets(p, core.PrepareProject(p))...)...)
}

// WorkForThisMachine takes WorkForDesktop back.
func WorkForThisMachine() { forDesktop = false }
