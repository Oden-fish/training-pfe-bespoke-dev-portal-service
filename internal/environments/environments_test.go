package environments_test

import (
	"strings"
	"testing"

	"training-pfe/bespoke-dev-portal-service/internal/environments"
)

func TestValidate(t *testing.T) {
	app := environments.App{Enabled: true}
	tests := []struct {
		name    string
		env     environments.Environment
		wantErr string // 空ならエラーにならない
	}{
		{"最小", environments.Environment{Name: "dev1", App: app}, ""},
		{"アプリなし", environments.Environment{Name: "sandbox"}, ""},
		{"20 文字", environments.Environment{Name: strings.Repeat("a", 20), App: app}, ""},
		{"タグつき", environments.Environment{Name: "x", App: environments.App{Enabled: true, Tags: map[string]string{"status": "sha-1a2b3c4"}}}, ""},
		{"名前なし", environments.Environment{App: app}, "name を指定"},
		{"21 文字", environments.Environment{Name: strings.Repeat("a", 21), App: app}, "20 文字以内"},
		{"大文字", environments.Environment{Name: "Dev1", App: app}, "英小文字で始め"},
		{"数字で始まる", environments.Environment{Name: "1dev", App: app}, "英小文字で始め"},
		{"- で終わる", environments.Environment{Name: "dev-", App: app}, "英小文字で始め"},
		{"アプリなしでタグ", environments.Environment{Name: "x", App: environments.App{Tags: map[string]string{"status": "v1"}}}, "app.enabled が false"},
		{"知らないサービス", environments.Environment{Name: "x", App: environments.App{Enabled: true, Tags: map[string]string{"admin": "v1"}}}, "サービスの名前ではありません"},
		{"空のタグ", environments.Environment{Name: "x", App: environments.App{Enabled: true, Tags: map[string]string{"status": ""}}}, "タグとして使えません"},
		{"タグに /", environments.Environment{Name: "x", App: environments.App{Enabled: true, Tags: map[string]string{"status": "a/b"}}}, "タグとして使えません"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.env.Validate()
			switch {
			case tt.wantErr == "" && err != nil:
				t.Errorf("Validate() = %v, want nil", err)
			case tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)):
				t.Errorf("Validate() = %v, want %q を含むエラー", err, tt.wantErr)
			}
		})
	}
}
