package forum

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	desktopUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
	mobileUserAgent  = "Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Mobile/15E148 Safari/604.1"
	maxPageBytes     = 8 << 20
)

type Scraper struct {
	BaseURL string
	Client  *http.Client
}

func NewScraper(baseURL string, client *http.Client) *Scraper {
	if strings.TrimSpace(baseURL) == "" {
		baseURL = DefaultBaseURL
	}
	if client == nil {
		client = &http.Client{Timeout: 25 * time.Second}
	}
	return &Scraper{BaseURL: strings.TrimRight(baseURL, "/"), Client: client}
}

// Fetch requests the guest-visible mobile page first, then retries with the
// desktop profile. Both responses are parsed locally; no cookies are stored.
func (s *Scraper) Fetch(ctx context.Context, tid int64) (*Parsed, error) {
	target := FetchURL(s.BaseURL, tid)
	base, _ := url.Parse(s.BaseURL)

	profiles := []struct {
		userAgent string
		source    string
	}{
		{mobileUserAgent, "mobile"},
		{desktopUserAgent, "desktop"},
	}
	var errs []string
	for _, profile := range profiles {
		body, status, err := s.get(ctx, target, profile.userAgent, base)
		if err != nil {
			errs = append(errs, fmt.Sprintf("%s：%v", profileLabel(profile.source), err))
			continue
		}
		if status != http.StatusOK {
			errs = append(errs, fmt.Sprintf("%s：论坛返回 HTTP %d", profileLabel(profile.source), status))
			continue
		}
		parsed, err := ParseHTML(body, profile.source)
		if err != nil {
			errs = append(errs, fmt.Sprintf("%s：%v", profileLabel(profile.source), err))
			continue
		}
		return parsed, nil
	}
	return nil, fmt.Errorf("抓取帖子 %d 失败（%s）", tid, strings.Join(errs, "；"))
}

func (s *Scraper) get(ctx context.Context, target, userAgent string, base *url.URL) ([]byte, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.6")

	client := *s.Client
	previousCheck := client.CheckRedirect
	client.CheckRedirect = func(next *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return fmt.Errorf("重定向次数过多")
		}
		if base != nil && !strings.EqualFold(next.URL.Hostname(), base.Hostname()) {
			return fmt.Errorf("页面重定向到了非论坛域名")
		}
		if previousCheck != nil {
			return previousCheck(next, via)
		}
		return nil
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxPageBytes+1))
	if err != nil {
		return nil, resp.StatusCode, err
	}
	if len(body) > maxPageBytes {
		return nil, resp.StatusCode, fmt.Errorf("页面超过 8 MiB 限制")
	}
	return body, resp.StatusCode, nil
}

func profileLabel(source string) string {
	if source == "mobile" {
		return "移动页"
	}
	return "桌面页"
}
