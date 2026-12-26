package deploykit_test

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/deploykitdev/deploykit"
)

func TestDeploymentPlan_Questions(t *testing.T) {
	t.Parallel()
	title := deploykit.TemplateQuestion{Label: "Title", Type: deploykit.QuestionText}
	secret := deploykit.TemplateQuestion{Label: "Client secret", Type: deploykit.QuestionPassword, Optional: true}
	plan := &deploykit.DeploymentPlan{
		Template: &deploykit.Template{Variables: []deploykit.TemplateVariable{
			{Name: "URL", From: "domains.web.url"},
			{Name: "KEY", Generate: &deploykit.TemplateSecret{Kind: deploykit.SecretPassword}},
			{Name: "TITLE", Ask: &title},
			{Name: "CLIENT_SECRET", Ask: &secret},
			{Name: "OTHER_SECRET", Ask: &secret},
		}},
		Answers: map[string]string{"TITLE": "Mine", "CLIENT_SECRET": "hunter2"},
		Secrets: map[string]string{"KEY": "generated"},
	}

	got := plan.Questions()
	want := []deploykit.AppQuestion{
		{Name: "TITLE", TemplateQuestion: title, Answer: "Mine", Answered: true},
		{Name: "CLIENT_SECRET", TemplateQuestion: secret, Answered: true},
		{Name: "OTHER_SECRET", TemplateQuestion: secret},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("questions=%+v, want %+v", got, want)
	}
	b, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	for _, leaked := range []string{"hunter2", "generated"} {
		if strings.Contains(string(b), leaked) {
			t.Errorf("%s has %q", b, leaked)
		}
	}
}

func TestDeploymentPlan_FirstSteps(t *testing.T) {
	t.Parallel()
	plan := &deploykit.DeploymentPlan{
		Template: &deploykit.Template{Next: []deploykit.TemplateStep{
			{Title: "Log in", Text: "The user is admin.", Open: "web", Show: []string{"PASSWORD"}},
			{Title: "Read the docs"},
		}},
		Secrets: map[string]string{"PASSWORD": "s3cret", "KEY": "not shown"},
	}
	got := plan.FirstSteps([]deploykit.AppDomain{{Name: "web", Host: "nas.local", HostPort: 3000}})
	want := []deploykit.AppStep{
		{Title: "Log in", Text: "The user is admin.", Open: "http://nas.local:3000", Show: []deploykit.AppSecret{{Name: "PASSWORD", Value: "s3cret"}}},
		{Title: "Read the docs"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("steps=%+v, want %+v", got, want)
	}
}

func TestAppProblem_Message(t *testing.T) {
	t.Parallel()
	seen := map[string]deploykit.AppProblemCode{}
	for _, tt := range []struct {
		problem deploykit.AppProblem
		want    string
	}{
		{deploykit.AppProblem{Code: deploykit.ProblemExited, Container: "web", ExitCode: new(1)}, "web ended with code 1."},
		{deploykit.AppProblem{Code: deploykit.ProblemExited, Container: "web"}, "web ended."},
		{deploykit.AppProblem{Code: deploykit.ProblemTimedOut, Container: "web"}, "web didn't get ready in time."},
		{deploykit.AppProblem{Code: deploykit.ProblemTimedOut}, "The app didn't get ready in time."},
		{deploykit.AppProblem{Code: deploykit.ProblemContainerGone, Container: "web"}, "web's container was deleted on the server."},
		{deploykit.AppProblem{Code: "from_a_newer_agent", Detail: "boom"}, "Something went wrong on the server."},
	} {
		text, params := tt.problem.Message()
		if got := text.Format(params); got != tt.want {
			t.Errorf("%+v: %q, want %q", tt.problem, got, tt.want)
		}
	}
	for _, code := range []deploykit.AppProblemCode{
		deploykit.ProblemImageNotFound, deploykit.ProblemImageDenied, deploykit.ProblemPullFailed, deploykit.ProblemPortTaken,
		deploykit.ProblemNoNetworkLeft, deploykit.ProblemDiskFull, deploykit.ProblemOutOfMemory, deploykit.ProblemExited, deploykit.ProblemUnhealthy, deploykit.ProblemTimedOut,
		deploykit.ProblemRefused, deploykit.ProblemContainerGone, deploykit.ProblemNoEngine, deploykit.ProblemNoRecord, "from_a_newer_agent",
	} {
		text, params := (&deploykit.AppProblem{Code: code, Detail: "Docker's own words"}).Message()
		got := text.Format(params)
		if other, ok := seen[got]; ok {
			t.Errorf("%s and %s say the same: %q", code, other, got)
		}
		if strings.Contains(got, "Docker's own words") {
			t.Errorf("%s repeats Docker: %q", code, got)
		}
		seen[got] = code
	}
}
