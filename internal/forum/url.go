package forum

import (
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

const DefaultBaseURL = "https://klpbbs.com"

var threadPathPattern = regexp.MustCompile(`^/thread-(\d+)(?:-\d+)*\.html$`)

// ParseThreadURL accepts the public thread URL forms used by the forum and
// returns the numeric thread ID. Only klpbbs.com links are accepted so that
// user input cannot turn the collector into an arbitrary URL fetcher.
func ParseThreadURL(raw string) (int64, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, fmt.Errorf("帖子链接不能为空")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return 0, fmt.Errorf("无法解析帖子链接：%w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return 0, fmt.Errorf("帖子链接必须以 http:// 或 https:// 开头")
	}
	host := strings.ToLower(u.Hostname())
	if host != "klpbbs.com" && host != "www.klpbbs.com" {
		return 0, fmt.Errorf("只支持 klpbbs.com 的帖子链接")
	}
	if u.User != nil {
		return 0, fmt.Errorf("帖子链接不能包含登录信息")
	}

	var tidText string
	if m := threadPathPattern.FindStringSubmatch(u.Path); len(m) == 2 {
		tidText = m[1]
	} else {
		q := u.Query()
		mod := q.Get("mod")
		if mod == "" || mod == "viewthread" {
			tidText = q.Get("tid")
		}
	}
	if tidText == "" {
		return 0, fmt.Errorf("链接中没有帖子 ID，请使用 thread-数字-1-1.html 或 forum.php?mod=viewthread&tid=数字 形式的链接")
	}
	tid, err := strconv.ParseInt(tidText, 10, 64)
	if err != nil || tid <= 0 {
		return 0, fmt.Errorf("帖子 ID 无效")
	}
	return tid, nil
}

func CanonicalThreadURL(tid int64) string {
	return fmt.Sprintf("https://klpbbs.com/thread-%d-1-1.html", tid)
}

func FetchURL(baseURL string, tid int64) string {
	return strings.TrimRight(baseURL, "/") + fmt.Sprintf("/forum.php?mod=viewthread&tid=%d&mobile=2", tid)
}
