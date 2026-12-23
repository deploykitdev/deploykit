package docker

import (
	"slices"
	"testing"

	"github.com/deploykitdev/deploykit"
)

func TestUnready(t *testing.T) {
	t.Parallel()
	template := &deploykit.Template{Containers: []deploykit.TemplateContainer{
		{Name: "checked", HealthCheck: &deploykit.TemplateHealthCheck{Test: []string{"CMD", "true"}}},
		{Name: "unchecked"},
		{Name: "once", RunOnce: true},
	}}
	ready := []state{
		{Service: "checked", State: "running", Health: "healthy"},
		{Service: "unchecked", State: "running"},
		{Service: "once", State: "exited"},
	}
	for _, tt := range []struct {
		name   string
		states []state
		want   []string
	}{
		{"Ready", ready, nil},
		{"HealthNotReportedYet", append([]state{{Service: "checked", State: "running"}}, ready[1:]...), []string{"checked"}},
		{"NotCreated", ready[1:], []string{"checked"}},
		{"Restarting", append([]state{{Service: "unchecked", State: "restarting"}}, ready[0], ready[2]), []string{"unchecked"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := unready(template, tt.states)
			if err != nil || !slices.Equal(got, tt.want) {
				t.Fatalf("waiting=%v err=%v, want %v", got, err, tt.want)
			}
		})
	}
}
