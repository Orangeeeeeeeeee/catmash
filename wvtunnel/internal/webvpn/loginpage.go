package webvpn

import (
	"errors"
	"html"
	"regexp"
	"strings"
)

type LoginPage struct {
	CSRF        string
	CaptchaID   string
	NeedCaptcha bool
}

var (
	inputTagRE  = regexp.MustCompile(`(?is)<input\b[^>]*>`)
	attributeRE = regexp.MustCompile(`(?is)([a-z_:][-a-z0-9_:.]*)\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s>]+))`)
)

func ParseLoginPage(page string) (LoginPage, error) {
	valueByName := make(map[string]string)
	for _, tag := range inputTagRE.FindAllString(page, -1) {
		values := make(map[string]string)
		for _, match := range attributeRE.FindAllStringSubmatch(tag, -1) {
			name := strings.ToLower(match[1])
			value := match[2]
			if value == "" {
				value = match[3]
			}
			if value == "" {
				value = match[4]
			}
			if _, exists := values[name]; !exists {
				values[name] = html.UnescapeString(value)
			}
		}
		name := strings.ToLower(values["name"])
		if name == "" {
			continue
		}
		if _, exists := valueByName[name]; !exists {
			valueByName[name] = values["value"]
		}
	}
	csrf := strings.TrimSpace(valueByName["_csrf"])
	if csrf == "" {
		return LoginPage{}, errors.New("登录页缺少 _csrf")
	}
	return LoginPage{
		CSRF:        csrf,
		CaptchaID:   valueByName["captcha_id"],
		NeedCaptcha: strings.EqualFold(valueByName["needcaptcha"], "true"),
	}, nil
}
