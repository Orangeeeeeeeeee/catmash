package clientapp

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"

	"golang.org/x/term"
)

type terminalPrompter struct {
	in     *os.File
	out    io.Writer
	reader *bufio.Reader
}

func newTerminalPrompter(in *os.File, out io.Writer) *terminalPrompter {
	return &terminalPrompter{in: in, out: out, reader: bufio.NewReader(in)}
}

func (p *terminalPrompter) readLine(label string) (string, error) {
	fmt.Fprint(p.out, label)
	line, err := p.reader.ReadString('\n')
	if err != nil && len(line) == 0 {
		return "", err
	}
	return strings.TrimSpace(line), nil
}

func (p *terminalPrompter) password(label string) (string, error) {
	fmt.Fprint(p.out, label)
	if term.IsTerminal(int(p.in.Fd())) {
		value, err := term.ReadPassword(int(p.in.Fd()))
		fmt.Fprintln(p.out)
		if err != nil {
			return "", err
		}
		return strings.TrimSpace(string(value)), nil
	}
	line, err := p.reader.ReadString('\n')
	if err != nil && len(line) == 0 {
		return "", err
	}
	return strings.TrimSpace(line), nil
}

func (p *terminalPrompter) Captcha(ctx context.Context, png []byte, lastMessage string) (string, error) {
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if lastMessage != "" {
		fmt.Fprintf(p.out, "\n上次登录失败: %s\n", lastMessage)
	}
	f, err := os.CreateTemp("", "wvtun-captcha-*.png")
	if err != nil {
		return "", fmt.Errorf("保存验证码图片失败: %w", err)
	}
	path := f.Name()
	if _, err := f.Write(png); err != nil {
		f.Close()
		os.Remove(path)
		return "", fmt.Errorf("写入验证码图片失败: %w", err)
	}
	if err := f.Close(); err != nil {
		os.Remove(path)
		return "", fmt.Errorf("写入验证码图片失败: %w", err)
	}
	defer os.Remove(path)
	if err := openWithDefaultApp(path); err != nil {
		fmt.Fprintf(p.out, "无法自动打开验证码图片: %v\n", err)
	}
	fmt.Fprintf(p.out, "验证码图片已保存到: %s\n", path)
	fmt.Fprint(p.out, "请输入验证码后回车: ")
	line, err := p.reader.ReadString('\n')
	if err != nil && len(line) == 0 {
		return "", err
	}
	return strings.TrimSpace(line), nil
}

func (p *terminalPrompter) ConfirmLogin(ctx context.Context, message string) (bool, error) {
	if ctx.Err() != nil {
		return false, ctx.Err()
	}
	answer, err := p.readLine(fmt.Sprintf("%s\n是否继续登录并踢掉其他已登录设备？[y/N]: ", message))
	if err != nil {
		return false, err
	}
	switch strings.ToLower(answer) {
	case "y", "yes", "是":
		return true, nil
	default:
		return false, nil
	}
}

func openWithDefaultApp(path string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", path)
	case "darwin":
		cmd = exec.Command("open", path)
	case "linux":
		cmd = exec.Command("xdg-open", path)
	default:
		return fmt.Errorf("当前系统不支持自动打开图片")
	}
	return cmd.Start()
}
