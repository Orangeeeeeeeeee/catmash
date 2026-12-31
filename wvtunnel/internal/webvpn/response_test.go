package webvpn

import "testing"

func TestParseLoginResponse(t *testing.T) {
	resp, err := parseLoginResponse(`{"success":false,"error":"INVALID_ACCOUNT","message":"[local]:用户名或密码错误；还剩4次机会"}`)
	if err != nil {
		t.Fatal(err)
	}
	if resp.Success || resp.Error != "INVALID_ACCOUNT" {
		t.Fatalf("unexpected response: %+v", resp)
	}
	if resp.Message != "用户名或密码错误；还剩4次机会" {
		t.Fatalf("message = %q", resp.Message)
	}

	resp, err = parseLoginResponse(`{"success":true,"url":"","data":"/portal"}`)
	if err != nil {
		t.Fatal(err)
	}
	if !resp.Success || resp.URL != "/portal" {
		t.Fatalf("unexpected response: %+v", resp)
	}
}
