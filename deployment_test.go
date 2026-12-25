package deploykit_test

import (
	"testing"

	"github.com/deploykitdev/deploykit"
)

func TestDeploymentStatus_Valid(t *testing.T) {
	t.Parallel()
	for s, want := range map[deploykit.DeploymentStatus]bool{
		deploykit.DeploymentInProgress: true,
		deploykit.DeploymentSucceeded:  true,
		deploykit.DeploymentFailed:     true,
		deploykit.DeploymentSuperseded: true,
		"":                             false,
		"lost":                         false,
	} {
		if got := s.Valid(); got != want {
			t.Errorf("%q.Valid()=%v, want %v", s, got, want)
		}
	}
}
