package deploykit_test

import (
	"strings"
	"testing"

	"github.com/deploykitdev/deploykit"
)

func TestValidateCredentials(t *testing.T) {
	t.Parallel()

	info := deploykit.ProviderInfo{Name: "hetzner", Fields: []deploykit.CredentialField{{Key: "token", Secret: true}}}
	for _, tt := range []struct {
		name   string
		creds  deploykit.Credentials
		fields []string
	}{
		{"OK", deploykit.Credentials{"token": "abc"}, nil},
		{"Missing", deploykit.Credentials{}, []string{"credentials.token"}},
		{"Nil", nil, []string{"credentials.token"}},
		{"Empty", deploykit.Credentials{"token": ""}, []string{"credentials.token"}},
		{"TooLong", deploykit.Credentials{"token": strings.Repeat("a", deploykit.MaxCredentialLen+1)}, []string{"credentials.token"}},
		{"Unknown", deploykit.Credentials{"token": "abc", "b": "1", "a": "2"}, []string{"credentials"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var got []string
			for _, f := range deploykit.ErrorFields(deploykit.ValidateCredentials(info, tt.creds)) {
				got = append(got, f.Field)
			}
			if strings.Join(got, ",") != strings.Join(tt.fields, ",") {
				t.Fatalf("fields=%v, want %v", got, tt.fields)
			}
		})
	}

	t.Run("NoFields", func(t *testing.T) {
		if err := deploykit.ValidateCredentials(deploykit.ProviderInfo{Name: "multipass"}, nil); err != nil {
			t.Fatal(err)
		}
	})
}

func TestServerOptions_Size(t *testing.T) {
	t.Parallel()

	opts := &deploykit.ServerOptions{
		Regions: []deploykit.Region{{ID: "fsn1"}, {ID: "hel1"}},
		Sizes: []deploykit.Size{
			{ID: "cx22", Regions: []deploykit.SizeRegion{{Region: "fsn1", MonthlyPrice: "4.51"}}},
			{ID: "cax11", Regions: []deploykit.SizeRegion{{Region: "fsn1"}, {Region: "hel1", MonthlyPrice: "4.49"}}},
		},
	}
	if sr, ok := opts.Size("cax11", "hel1"); !ok || sr.MonthlyPrice != "4.49" {
		t.Fatalf("Size=%v, %v", sr, ok)
	}
	if _, ok := opts.Size("cx22", "hel1"); ok {
		t.Fatal("cx22 isn't offered in hel1")
	}
	if _, ok := opts.Size("cx99", "fsn1"); ok {
		t.Fatal("cx99 isn't a size")
	}
}
