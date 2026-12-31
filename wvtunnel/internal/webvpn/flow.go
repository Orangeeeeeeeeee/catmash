package webvpn

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

const maxLoginAttempts = 8

type Prompter interface {
	// Captcha receives the PNG bytes and the message from the previous failed
	// login attempt (empty on the first attempt) and returns the user's input.
	Captcha(ctx context.Context, png []byte, lastMessage string) (string, error)
	// ConfirmLogin is called for NEED_CONFIRM. Returning true means the user
	// wants to continue and kick the other session.
	ConfirmLogin(ctx context.Context, message string) (bool, error)
}

type LoginError struct {
	Code    string
	Message string
}

func (e *LoginError) Error() string {
	if e.Message != "" {
		return e.Message
	}
	if e.Code != "" {
		return "登录失败: " + e.Code
	}
	return "登录失败"
}

func displayMessage(resp LoginResponse) string {
	switch {
	case strings.TrimSpace(resp.Message) != "":
		return strings.TrimSpace(resp.Message)
	case strings.TrimSpace(resp.URL) != "":
		return strings.TrimSpace(resp.URL)
	case strings.TrimSpace(resp.Error) != "":
		return strings.TrimSpace(resp.Error)
	default:
		return "登录失败"
	}
}

func (c *Client) LoginInteractive(ctx context.Context, username, password string, prompter Prompter) error {
	needCaptcha := false
	lastMessage := ""
	for attempt := 0; attempt < maxLoginAttempts; attempt++ {
		page, err := c.FetchLoginPage(ctx)
		if err != nil {
			return err
		}
		captcha := ""
		if needCaptcha || page.NeedCaptcha {
			if prompter == nil {
				return &LoginError{Code: "CAPTCHA_REQUIRED", Message: "需要输入验证码"}
			}
			png, err := c.FetchCaptcha(ctx, page.CaptchaID)
			if err != nil {
				return err
			}
			captcha, err = prompter.Captcha(ctx, png, lastMessage)
			if err != nil {
				return err
			}
			captcha = strings.TrimSpace(captcha)
			if captcha == "" {
				return errors.New("验证码不能为空")
			}
		}
		resp, err := c.Login(ctx, page, username, password, captcha)
		if err != nil {
			return err
		}
		if resp.Success {
			return nil
		}
		switch resp.Error {
		case "NEED_CONFIRM":
			msg := displayMessage(resp)
			if msg == "" || msg == "NEED_CONFIRM" {
				msg = "该账号已经登录，继续登录将踢掉其他已登录设备。"
			}
			if prompter == nil {
				return &LoginError{Code: "NEED_CONFIRM", Message: msg}
			}
			ok, err := prompter.ConfirmLogin(ctx, msg)
			if err != nil {
				return err
			}
			if !ok {
				return &LoginError{Code: "NEED_CONFIRM", Message: "已取消继续登录"}
			}
			confirmed, err := c.ConfirmLogin(ctx)
			if err != nil {
				return err
			}
			if confirmed.Success {
				return nil
			}
			return &LoginError{Code: "CONFIRM_FAILED", Message: displayMessage(confirmed)}
		case "INVALID_ACCOUNT", "CAPTCHA_FAILED", "TOO_MANY_ATTEMPTS", "IP_FORBIDDEN":
			lastMessage = displayMessage(resp)
			needCaptcha = true
			continue
		case "NEED_TWO_STEP", "NEED_TWO_STEP_TOTP":
			return &LoginError{Code: resp.Error, Message: "该账号需要两步验证，当前客户端暂不支持。 " + displayMessage(resp)}
		case "WECHAT_BINDING":
			return &LoginError{Code: resp.Error, Message: "该账号需要绑定微信，当前客户端暂不支持。 " + displayMessage(resp)}
		case "WEEK_PASSWORD_FORBID", "WEEK_PASSWORD_CHECK", "INVALID_FAILURETIME":
			return &LoginError{Code: resp.Error, Message: displayMessage(resp)}
		default:
			return &LoginError{Code: resp.Error, Message: displayMessage(resp)}
		}
	}
	return fmt.Errorf("登录重试次数过多（%d 次）", maxLoginAttempts)
}
