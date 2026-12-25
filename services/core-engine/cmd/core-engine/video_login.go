package main

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// 平台登录是否有效：看登录凭证本身，不看有没有保存过文件。

var videoPlatformLabels = map[string]string{"tiktok": "TikTok", "douyin": "抖音", "hongguo": "红果短剧", "bilibili": "哔哩哔哩", "xiaohongshu": "小红书"}

func videoPlatformLabel(platform string) string {
	return firstNonEmpty(videoPlatformLabels[platform], platform)
}

// loginSessionCookies names the cookies that carry a signed-in session (any one is enough).
// 小红书会给访客也发 web_session，仅凭 cookie 分不出来，所以只能排除「完全没有」的情况。
var loginSessionCookies = map[string][]string{
	"tiktok":      {"sessionid", "sessionid_ss"},
	"douyin":      {"sessionid", "sessionid_ss"},
	"bilibili":    {"SESSDATA"},
	"xiaohongshu": {"web_session"},
	"hongguo":     {"sessionid", "sessionid_ss"},
}

const (
	loginNone    = "none"    // 没有保存过
	loginGuest   = "guest"   // 只有访客信息
	loginSaved   = "saved"   // 红果：不登录也能用，保存的是网页信息
	loginExpired = "expired" // 登录凭证过期或已被平台拒绝
	loginValid   = "valid"
)

// sessionState inspects the login cookies and returns the usable credential, if any.
func sessionState(platform string, cookies []videoCookie, now time.Time) (state, session string) {
	if len(cookies) == 0 {
		return loginNone, ""
	}
	state = loginGuest
	for _, name := range loginSessionCookies[platform] {
		for _, c := range cookies {
			if c.Name != name || strings.TrimSpace(c.Value) == "" || !cookieDomainAllowed(platform, c.Domain) {
				continue
			}
			if c.Expires <= 0 || c.Expires > float64(now.Unix()) {
				return loginValid, c.Value
			}
			state = loginExpired
		}
	}
	if state == loginGuest && platform == "hongguo" {
		state = loginSaved
	}
	return state, ""
}

func rejectedLoginFile(platform string) string {
	return filepath.Join(videoDataDir, "video-accounts", platform+".rejected")
}

func sessionMark(session string) string {
	sum := sha256.Sum256([]byte(session))
	return hex.EncodeToString(sum[:])
}

// rejectLogin remembers that the platform no longer accepts this login. The mark
// belongs to one credential, so a login saved in the meantime is not affected.
func rejectLogin(platform, session string) {
	if videoDataDir != "" && session != "" {
		_ = os.WriteFile(rejectedLoginFile(platform), []byte(sessionMark(session)), 0o600)
	}
}

func videoLoginState(platform string) string {
	state, session := sessionState(platform, loadVideoCookies(platform), time.Now())
	if state == loginValid {
		if b, err := os.ReadFile(rejectedLoginFile(platform)); err == nil && string(b) == sessionMark(session) {
			return loginExpired
		}
	}
	return state
}

// checkNewLogin explains what is missing. fromFile: the user pasted a cookies.txt export.
func checkNewLogin(platform string, cookies []videoCookie, fromFile bool) error {
	label, name := videoPlatformLabel(platform), loginSessionCookies[platform][0]
	if fromFile && len(cookies) == 0 {
		return errors.New("内容格式不对，请粘贴 Netscape 格式的 cookies.txt 全文（每行 7 列，用 Tab 分隔）")
	}
	var own []videoCookie
	for _, c := range cookies {
		if cookieDomainAllowed(platform, c.Domain) {
			own = append(own, c)
		}
	}
	state, _ := sessionState(platform, own, time.Now())
	switch state {
	case loginNone:
		if fromFile {
			return fmt.Errorf("里面没有 %s 的登录信息，请在 %s 页面导出 cookies.txt", loginPlatforms[platform][0], label)
		}
		return fmt.Errorf("没有拿到 %s 的登录信息，请在登录窗口登录成功后再点「完成登录」", label)
	case loginExpired:
		return fmt.Errorf("登录凭证 %s 已过期，请重新登录 %s", name, label)
	case loginGuest:
		if fromFile {
			return fmt.Errorf("缺少登录凭证 %s，里面只有访客信息。请先在浏览器登录 %s，再重新导出 cookies.txt", name, label)
		}
		return fmt.Errorf("还没有登录成功（缺少登录凭证 %s），请在登录窗口登录 %s 后再点「完成登录」", name, label)
	}
	return nil
}

// ---------------------------------------------------------------- 失败原因

const (
	failLoginRequired = "login_required"
	failLoginExpired  = "login_expired"
	failLoginApply    = "login_apply" // 登录信息没有在下载器里生效
	failRegion        = "region"
	failLocked        = "locked"
	failUnavailable   = "unavailable"
	failTimeout       = "timeout"
)

// videoFailure is an error the page can offer a matching button for.
type videoFailure struct {
	code, platform, msg string
}

func (e *videoFailure) Error() string { return e.msg }

func newVideoFailure(code, platform string) error {
	label := videoPlatformLabel(platform)
	msg := map[string]string{
		failLoginRequired: label + " 还没有登录，请点「登录」，登录后会自动重试",
		failLoginExpired:  label + " 登录已过期，请点「重新登录」，登录后会自动重试",
		failLoginApply:    "登录信息没有在下载器里生效，已自动刷新过仍不行。请点「重试」，还不行就点「重新登录」",
		failRegion:        "没有连上美区 TikTok（代理没开，或出口不是美国）。请点「代理设置」填写美国节点并测试，再点「重试」",
		failLocked:        "本集需要解锁才能观看。请先在 " + label + " 里用同一账号解锁，再点「重试」",
		failUnavailable:   "本集在 " + label + " 上看不了（已下架，或当前账号和地区没有权限），请先下载其他分集",
		failTimeout:       "等待播放超时，请点「重试」。多次超时请检查网络或代理速度",
	}[code]
	if msg == "" {
		return nil
	}
	return &videoFailure{code: code, platform: platform, msg: msg}
}

// videoFailCode lets the page pick buttons without parsing the message.
func videoFailCode(err error) string {
	var f *videoFailure
	if errors.As(err, &f) {
		return f.code
	}
	var login *videoLoginError
	if errors.As(err, &login) {
		if videoLoginState(login.platform) == loginExpired {
			return failLoginExpired
		}
		return failLoginRequired
	}
	return ""
}

// workerFailure turns a downloader reply into an error, using this side's
// knowledge of the saved login. cookies are those sent with the request.
func workerFailure(platform string, reply workerReply, cookies []videoCookie) error {
	code := reply.Code
	if code == "" && platform == "tiktok" && strings.Contains(reply.Error, "未登录美区") {
		code = failLoginRequired // 旧版下载组件
	}
	state, session := sessionState(platform, cookies, time.Now())
	switch code {
	case failLoginRequired:
		if state != loginValid && videoLoginState(platform) == loginExpired {
			code = failLoginExpired
		}
	case failLoginExpired:
		if state == loginValid {
			rejectLogin(platform, session)
		}
	}
	if err := newVideoFailure(code, platform); err != nil {
		return err
	}
	msg := reply.Error
	// 独立下载器的界面说法，工具箱里没有对应的地方
	for _, ui := range []string{"右侧", "面板", "国内浏览器"} {
		if strings.Contains(msg, ui) {
			return errors.New(videoPlatformLabel(platform) + " 没有取到视频，请重新复制分享链接，或点「网页识别」登录并播放一次后重试")
		}
	}
	for _, c := range cookies {
		if len(c.Value) >= 6 {
			msg = strings.ReplaceAll(msg, c.Value, "***")
		}
	}
	return errors.New(msg)
}
