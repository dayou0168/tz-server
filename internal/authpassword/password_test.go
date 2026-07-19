package authpassword

import "testing"

func TestHashAndVerify(t *testing.T) {
	password := "test-only-password"
	hash, err := Hash(password)
	if err != nil {
		t.Fatal(err)
	}
	if hash == password || !Verify(hash, password) || Verify(hash, "test-only-wrong") {
		t.Fatal("password hash verification contract failed")
	}
}

func TestValidateCountsUnicodeCodePoints(t *testing.T) {
	if err := Validate("七个字符呀呀呀"); err == nil {
		t.Fatal("seven-code-point password unexpectedly accepted")
	}
	if err := Validate("八个字符呀呀呀呀"); err != nil {
		t.Fatalf("eight-code-point password rejected: %v", err)
	}
}
