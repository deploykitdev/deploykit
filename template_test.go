package deploykit_test

import (
	"encoding/base64"
	"encoding/hex"
	"maps"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/deploykitdev/deploykit"
)

func TestTemplate_Render(t *testing.T) {
	t.Parallel()
	template := &deploykit.Template{
		Containers: []deploykit.TemplateContainer{{
			Name: "web",
			Environment: []deploykit.TemplateEnv{
				{Name: "URL", Value: new("${SCHEME}://${host}/")},
				{Name: "PRICE", Value: new("$$5 $${host}")},
				{Name: "ANSWERED"},
				{Name: "UNANSWERED"},
			},
		}},
		Files: []deploykit.TemplateFile{
			{Path: "templates/app.conf", Content: []byte("host ${host} uri $uri cost $$5 literal $${host}")},
			{Path: "files/app.conf", Content: []byte("${host}")},
		},
	}
	got := template.Render(map[string]string{"SCHEME": "https", "host": "$$a${SCHEME}", "ANSWERED": "$$yes"})

	environment := map[string]string{}
	for _, e := range got.Containers[0].Environment {
		environment[e.Name] = *e.Value
	}
	want := map[string]string{"URL": "https://$$a${SCHEME}/", "PRICE": "$5 ${host}", "ANSWERED": "$$yes"}
	if !maps.Equal(environment, want) {
		t.Errorf("environment=%q, want %q", environment, want)
	}
	if got, want := string(got.Files[0].Content), "host $$a${SCHEME} uri $uri cost $$5 literal ${host}"; got != want {
		t.Errorf("template=%q, want %q", got, want)
	}
	if got := string(got.Files[1].Content); got != "${host}" {
		t.Errorf("a file outside templates was rendered: %q", got)
	}
	if *template.Containers[0].Environment[0].Value != "${SCHEME}://${host}/" || len(template.Containers[0].Environment) != 4 {
		t.Error("the original changed")
	}
}

func TestTemplate_CompleteAnswers(t *testing.T) {
	t.Parallel()
	template := &deploykit.Template{Variables: []deploykit.TemplateVariable{
		{Name: "TITLE", Ask: &deploykit.TemplateQuestion{}},
		{Name: "COLOR", Ask: &deploykit.TemplateQuestion{Default: "blue", Options: []deploykit.TemplateOption{{Value: "red"}, {Value: "blue"}}}},
		{Name: "FOOTER", Ask: &deploykit.TemplateQuestion{Optional: true}},
		{Name: "URL", From: "domains.web.url"},
		{Name: "EMAIL", Ask: &deploykit.TemplateQuestion{Type: deploykit.QuestionEmail, Optional: true}},
		{Name: "LIMIT", Ask: &deploykit.TemplateQuestion{Type: deploykit.QuestionNumber, Optional: true}},
	}}

	t.Run("OK", func(t *testing.T) {
		t.Parallel()
		got, err := template.CompleteAnswers(map[string]string{"TITLE": "Mine", "FOOTER": ""})
		if err != nil {
			t.Fatal(err)
		}
		if want := map[string]string{"TITLE": "Mine", "COLOR": "blue"}; !maps.Equal(got, want) {
			t.Fatalf("answers=%v, want %v", got, want)
		}
	})

	t.Run("ErrInvalid", func(t *testing.T) {
		t.Parallel()
		_, err := template.CompleteAnswers(map[string]string{"COLOR": "pink", "URL": "x"})
		if code := deploykit.ErrorCode(err); code != deploykit.EINVALID {
			t.Fatalf("code=%q, want %q", code, deploykit.EINVALID)
		}
		got := map[string]string{}
		for _, f := range deploykit.ErrorFields(err) {
			got[f.Field] = f.Code
		}
		want := map[string]string{"TITLE": deploykit.FieldRequired, "COLOR": deploykit.FieldInvalid, "URL": deploykit.FieldInvalid}
		if !maps.Equal(got, want) {
			t.Fatalf("fields=%v, want %v", got, want)
		}
	})

	for _, tt := range []struct{ name, answer, code string }{
		{"EMAIL", "jo@example.com", ""},
		{"EMAIL", "jo", deploykit.FieldInvalid},
		{"LIMIT", "10", ""},
		{"LIMIT", "-0.5", ""},
		{"LIMIT", "ten", deploykit.FieldInvalid},
		{"LIMIT", "1e9", deploykit.FieldInvalid},
		{"FOOTER", strings.Repeat("é", deploykit.MaxTemplateAnswerLen), ""},
		{"FOOTER", strings.Repeat("é", deploykit.MaxTemplateAnswerLen+1), deploykit.FieldTooLong},
	} {
		_, err := template.CompleteAnswers(map[string]string{"TITLE": "Mine", tt.name: tt.answer})
		code := ""
		if fields := deploykit.ErrorFields(err); len(fields) > 0 {
			code = fields[0].Code
		}
		if code != tt.code {
			t.Errorf("%s=%.20q: %q, want %q", tt.name, tt.answer, code, tt.code)
		}
	}
}

func TestTemplate_NewValues(t *testing.T) {
	t.Parallel()
	template := &deploykit.Template{Variables: []deploykit.TemplateVariable{
		{Name: "URL", From: "domains.web.url"},
		{Name: "SECRET", Generate: &deploykit.TemplateSecret{Kind: deploykit.SecretHex, Bytes: 16}},
		{Name: "TITLE", Ask: &deploykit.TemplateQuestion{}},
		{Name: "FOOTER", Ask: &deploykit.TemplateQuestion{Optional: true}},
	}}
	got, secrets := template.NewValues(map[string]string{"domains.web.url": "https://a.example"}, map[string]string{"TITLE": "Mine"}, nil)
	if len(got["SECRET"]) != 32 {
		t.Errorf("SECRET=%q", got["SECRET"])
	}
	want := map[string]string{"URL": "https://a.example", "TITLE": "Mine", "SECRET": got["SECRET"]}
	if !maps.Equal(got, want) {
		t.Errorf("values=%v, want %v", got, want)
	}
	if want := map[string]string{"SECRET": got["SECRET"]}; !maps.Equal(secrets, want) {
		t.Errorf("secrets=%v, want %v", secrets, want)
	}

	t.Run("NextDeploymentKeepsSecrets", func(t *testing.T) {
		next := *template
		next.Variables = append(slices.Clone(template.Variables), deploykit.TemplateVariable{Name: "ADDED", Generate: &deploykit.TemplateSecret{Kind: deploykit.SecretPassword}})
		kept := map[string]string{"SECRET": secrets["SECRET"], "DROPPED": "x"}
		values, all := next.NewValues(nil, nil, kept)
		if values["SECRET"] != secrets["SECRET"] || values["ADDED"] == "" {
			t.Errorf("values=%v, want SECRET=%s and a new ADDED", values, secrets["SECRET"])
		}
		if want := map[string]string{"SECRET": secrets["SECRET"], "ADDED": values["ADDED"]}; !maps.Equal(all, want) {
			t.Errorf("secrets=%v, want %v", all, want)
		}
		if len(kept) != 2 {
			t.Errorf("the last deployment's secrets changed: %v", kept)
		}
	})
}

func TestTemplateSecret_New(t *testing.T) {
	t.Parallel()
	password := &deploykit.TemplateSecret{Kind: deploykit.SecretPassword}
	if a, b := password.New(), password.New(); a == b || !regexp.MustCompile(`^[A-Za-z0-9]{20,}$`).MatchString(a) {
		t.Errorf("passwords %q and %q", a, b)
	}
	if b, err := hex.DecodeString((&deploykit.TemplateSecret{Kind: deploykit.SecretHex, Bytes: 32}).New()); err != nil || len(b) != 32 {
		t.Errorf("hex of %d bytes, err=%v", len(b), err)
	}
	if b, err := base64.StdEncoding.DecodeString((&deploykit.TemplateSecret{Kind: deploykit.SecretBase64, Bytes: 48}).New()); err != nil || len(b) != 48 {
		t.Errorf("base64 of %d bytes, err=%v", len(b), err)
	}
}
