package precapture

import "testing"

func TestMisread(t *testing.T) {
	for cmd, want := range map[string]bool{
		"rm f\r\necho done":             true,
		"cp keep a\r":                   true,
		"cd y=~; git clean -fdx":        true,
		"cd sub && truncate -s0 a:~":    true,
		"cd sub && mv ../keep a:~":      true,
		"mv keep x=~":                   true,
		"echo x > a:~":                  true,
		"rm f > a:~":                    true,
		"x=a:~ ls; echo $(cp keep b:~)": true,
		"cd sub && rm a:~":              false,
		"cd x:~ && rm f":                false,
		"command cd x:~ && rm ./a=~":    false,
		"(cd sub && rm ./a=~)":          false,
		"rm -rf 'z:~' && cp keep 'b:~'": false,
		"cp keep b":                     false,
		`[[ $a =~ x ]] && echo matched`: false,
		"cp ~/a b && ls ~":              false,
		"echo a=~ > /dev/null":          false,
		"printf %s a:~ > out":           false,
		"echo a:~ | xargs rm":           true,
	} {
		if got := Misread(cmd); got != want {
			t.Errorf("Misread(%q) = %v, want %v", cmd, got, want)
		}
	}
}
