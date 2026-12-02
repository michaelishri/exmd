package doc

import (
	"reflect"
	"testing"
)

func strp(s string) *string { return &s }

func seedLayer(source string, declare bool, kv ...string) EnvLayer {
	l := EnvLayer{Source: source, Declare: declare}
	for i := 0; i+1 < len(kv); i += 2 {
		l.Vars = append(l.Vars, EnvVar{Name: kv[i], Value: kv[i+1]})
	}
	return l
}

func TestResolveGlobalsPrecedence(t *testing.T) {
	newDoc := func() *Document {
		return &Document{Globals: map[string]*string{"A": strp("default"), "B": nil}}
	}
	for _, tc := range []struct {
		name      string
		layers    []EnvLayer
		overrides map[string]string
		want      map[string]string
	}{
		{"default and bare", nil, nil, map[string]string{"A": "default"}},
		{"environment fills a bare global", []EnvLayer{seedLayer("shell", false, "B", "x")}, nil,
			map[string]string{"A": "default", "B": "x"}},
		{"environment beats default", []EnvLayer{seedLayer("shell", false, "A", "shell")}, nil,
			map[string]string{"A": "shell"}},
		{"later layer beats earlier", []EnvLayer{
			seedLayer("shell", false, "A", "shell"), seedLayer(".env", false, "A", "dot"), seedLayer("f.env", true, "A", "file"),
		}, nil, map[string]string{"A": "file"}},
		{"override beats all", []EnvLayer{seedLayer("f.env", true, "A", "file")}, map[string]string{"A": "set"},
			map[string]string{"A": "set"}},
		{"empty value is a value", []EnvLayer{seedLayer("shell", false, "A", "")}, nil,
			map[string]string{"A": ""}},
		{"only declaring layers add names", []EnvLayer{
			seedLayer("shell", false, "N", "1"), seedLayer("f.env", true, "M", "2"),
		}, nil, map[string]string{"A": "default", "M": "2"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := newDoc()
			d.ApplyEnv(tc.layers)
			got, diags := d.ResolveGlobals(tc.overrides)
			if len(diags) != 0 {
				t.Fatalf("diagnostics: %v", diags)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("globals = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestApplyEnvDeclaresFromAnEmptyDocument(t *testing.T) {
	d := &Document{}
	d.ApplyEnv([]EnvLayer{seedLayer("f.env", true, "X", "1")})
	if _, ok := d.Globals["X"]; !ok {
		t.Fatal("X was not declared")
	}
	if d.Globals["X"] != nil {
		t.Error("an env-file global has no frontmatter default")
	}
	if seed := d.EnvSeeds["X"]; seed.Value != "1" || seed.Source != "f.env" {
		t.Errorf("seed = %+v", seed)
	}
}

func TestOverrideOfAnEnvFileGlobalIsAllowed(t *testing.T) {
	d := &Document{}
	d.ApplyEnv([]EnvLayer{seedLayer("f.env", true, "X", "1")})
	if _, diags := d.ResolveGlobals(map[string]string{"X": "2"}); len(diags) != 0 {
		t.Errorf("--set of an env-file global was refused: %v", diags)
	}
	if _, diags := d.ResolveGlobals(map[string]string{"Y": "2"}); len(diags) == 0 {
		t.Error("--set of an unknown name must still be refused")
	}
}

func TestEnvSeeded(t *testing.T) {
	d := &Document{Globals: map[string]*string{"A": nil}}
	d.ApplyEnv([]EnvLayer{seedLayer("shell", false, "A", "v")})
	if !d.EnvSeeded("A", "v") || d.EnvSeeded("A", "other") || d.EnvSeeded("B", "v") {
		t.Error("EnvSeeded must match only the seeded name and value")
	}
}
