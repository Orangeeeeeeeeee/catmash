package webvpn

import "testing"

func TestParseLoginPage(t *testing.T) {
	html := `<form>
<input type="hidden" name="_csrf" value="csrf-token-1">
<input type="hidden" name="captcha_id" value="abc123">
<input type="hidden" name="needCaptcha" value="false">
<input type="password" name="password">
</form>`
	page, err := ParseLoginPage(html)
	if err != nil {
		t.Fatal(err)
	}
	if page.CSRF != "csrf-token-1" || page.CaptchaID != "abc123" || page.NeedCaptcha {
		t.Fatalf("unexpected page: %+v", page)
	}
}

func TestParseLoginPageRejectsMissingCSRF(t *testing.T) {
	if _, err := ParseLoginPage(`<input name="captcha_id" value="x">`); err == nil {
		t.Fatal("missing _csrf must fail")
	}
}

func TestParseLoginPageNeedCaptcha(t *testing.T) {
	page, err := ParseLoginPage(`<input name="_csrf" value="c"><input name="needCaptcha" value="TRUE">`)
	if err != nil {
		t.Fatal(err)
	}
	if !page.NeedCaptcha {
		t.Fatal("needCaptcha TRUE must be recognized")
	}
}
