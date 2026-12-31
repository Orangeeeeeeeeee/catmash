package webvpn

import "testing"

func TestEncryptPasswordVectors(t *testing.T) {
	cases := map[string]string{
		"Test@123":          "77726476706e6973617765736f6d6521d26dc874bb0adc79",
		"aaaaaaaaaaaaaaaa":  "77726476706e6973617765736f6d6521e769da619a5a8f2bd1d57922829dac31",
		"xxxxxxxxxxxxxxxxx": "77726476706e6973617765736f6d6521fe70c37883439632c8cc603b9b84b52891",
		"密码Abc123!":         "77726476706e6973617765736f6d652163a73de75bbaaf28d3852a70c2",
	}
	for password, want := range cases {
		got, err := EncryptPassword(password)
		if err != nil {
			t.Fatalf("EncryptPassword(%q): %v", password, err)
		}
		if got != want {
			t.Errorf("EncryptPassword(%q) = %s, want %s", password, got, want)
		}
	}
}

func TestEncryptTargetVector(t *testing.T) {
	got, err := EncryptTarget("10.0.0.10")
	if err != nil {
		t.Fatal(err)
	}
	want := "77726476706e69737468656265737421a1a70fcc696026012e"
	if got != want {
		t.Fatalf("EncryptTarget = %s, want %s", got, want)
	}
}
