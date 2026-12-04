package version

import "testing"

func TestResolve(t *testing.T) {
	tests := []struct {
		name   string
		linker string
		module string
		want   string
	}{
		{name: "linker wins", linker: "v0.1.0", module: "v9.9.9", want: "v0.1.0"},
		{name: "module version", linker: "", module: "v0.1.0", want: "v0.1.0"},
		{name: "local build", linker: "", module: "(devel)", want: "dev"},
		{name: "unknown build", linker: "", module: "", want: "dev"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := resolve(test.linker, test.module); got != test.want {
				t.Errorf("resolve(%q, %q) = %q, want %q", test.linker, test.module, got, test.want)
			}
		})
	}
}
