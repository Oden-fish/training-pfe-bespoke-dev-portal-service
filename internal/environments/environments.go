// Package environments は、開発環境(プラットフォームの API の Environment)を扱う。
//
// ポータルの利用者(アプリチーム)には、Kubernetes のリソースの形(apiVersion、metadata、spec など)を見せず、
// このパッケージの Environment の形だけを見せる。裏側の仕組み(Crossplane、vCluster)を変えても、
// ポータルの API は変えずに済む。
package environments

import (
	"context"
	"errors"
	"fmt"
	"regexp"
)

// Services は、タグを指定できるサービスの名前(chart の services.<名前>)。
var Services = []string{"application", "status", "notification", "portal"}

// Environment は、ポータルが扱う開発環境。
type Environment struct {
	Name   string  `json:"name"`
	App    App     `json:"app"`
	Status *Status `json:"status,omitempty"`
}

// App は、環境に入れる与信審査アプリ。
type App struct {
	// Enabled は、アプリと、アプリが使うデータサービスを入れるか。false なら空のクラスターだけを作る。
	Enabled bool `json:"enabled"`
	// ChartVersion は、アプリの chart のバージョン。空ならプラットフォームの既定のバージョン。
	ChartVersion string `json:"chartVersion,omitempty"`
	// Tags は、サービスごとのイメージのタグ(キーは Services のどれか)。指定しないサービスは chart の既定のタグ。
	Tags map[string]string `json:"tags,omitempty"`
}

// Status は、環境の状態。
type Status struct {
	// Ready は、環境を使えるか(クラスターとアプリの準備ができたか)。
	Ready bool `json:"ready"`
	// Namespace は、環境の名前空間(ホストのクラスター)。
	Namespace string `json:"namespace,omitempty"`
	// Message は、準備ができていないときの理由。
	Message string `json:"message,omitempty"`
	// ConnectCommand は、環境のクラスターに接続するコマンド。
	ConnectCommand string `json:"connectCommand,omitempty"`
	// URL は、アプリの URL。
	URL string `json:"url,omitempty"`
	// ChartVersion は、入れたアプリの chart のバージョン。
	ChartVersion string `json:"chartVersion,omitempty"`
	// Deleting は、削除中か。
	Deleting bool `json:"deleting,omitempty"`
}

// Store は、開発環境の一覧、作成、削除を行う。
type Store interface {
	List(ctx context.Context) ([]Environment, error)
	Get(ctx context.Context, name string) (Environment, error)
	Create(ctx context.Context, env Environment) (Environment, error)
	Delete(ctx context.Context, name string) error
}

var (
	// ErrNotFound は、指定した名前の環境が無いことを表す。
	ErrNotFound = errors.New("環境が見つかりません")
	// ErrAlreadyExists は、同じ名前の環境がすでにあることを表す。
	ErrAlreadyExists = errors.New("同じ名前の環境がすでにあります")
)

// ValidationError は、入力の誤りを表す。
type ValidationError struct {
	Message string
}

func (e *ValidationError) Error() string { return e.Message }

// MaxNameLength は、環境の名前の最大の長さ。
// 環境の名前は、データサービスなどの名前の先頭に付く(例: Kafka の Pod は <名前>-broker-<名前>-broker-pool-0)。
// Kubernetes の名前の上限(63 文字)を超えないように短くしている。
const MaxNameLength = 20

var (
	namePattern = regexp.MustCompile(`^[a-z]([-a-z0-9]*[a-z0-9])?$`)
	tagPattern  = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}$`)
)

// Validate は、作成する環境の入力を確かめる。
func (e Environment) Validate() error {
	switch {
	case e.Name == "":
		return &ValidationError{"name を指定してください"}
	case len(e.Name) > MaxNameLength:
		return &ValidationError{fmt.Sprintf("name は %d 文字以内にしてください", MaxNameLength)}
	case !namePattern.MatchString(e.Name):
		return &ValidationError{"name は英小文字で始め、英小文字、数字、- だけを使ってください(最後は英小文字か数字)"}
	}
	if !e.App.Enabled && (e.App.ChartVersion != "" || len(e.App.Tags) > 0) {
		return &ValidationError{"app.enabled が false のときは、chartVersion と tags を指定できません"}
	}
	for service, tag := range e.App.Tags {
		if !isService(service) {
			return &ValidationError{fmt.Sprintf("app.tags の %q は、サービスの名前ではありません(%v のどれか)", service, Services)}
		}
		if !tagPattern.MatchString(tag) {
			return &ValidationError{fmt.Sprintf("app.tags.%s の %q は、イメージのタグとして使えません", service, tag)}
		}
	}
	return nil
}

func isService(name string) bool {
	for _, s := range Services {
		if s == name {
			return true
		}
	}
	return false
}
