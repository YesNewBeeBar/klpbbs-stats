package forum

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/PuerkitoBio/goquery"

	"klpbbs-stats/internal/model"
)

type Parsed struct {
	Title       string
	Views       *int64
	Replies     *int64
	Attachments []model.Attachment
	Source      string
	Warnings    []string
}

func (p *Parsed) DownloadsTotal() *int64 {
	if p == nil {
		return nil
	}
	if len(p.Attachments) == 0 {
		zero := int64(0)
		return &zero
	}
	var total int64
	for _, a := range p.Attachments {
		if a.Downloads == nil {
			return nil
		}
		total += *a.Downloads
	}
	return &total
}

var (
	downloadCountPattern = regexp.MustCompile(`下载次数\s*[:：]\s*([0-9][0-9,]*)\s*(万)?`)
	sizePattern          = regexp.MustCompile(`([0-9]+(?:\.[0-9]+)?\s*(?:B|KB|MB|GB|TB))`)
	wapStatsPattern      = regexp.MustCompile(`([0-9][0-9,]*)\s*回复\s*([0-9][0-9,]*)\s*阅读`)
	plainCountPattern    = regexp.MustCompile(`^[0-9][0-9,]*$`)
)

// ParseHTML recognizes both public templates: the WAP page returned to a
// mobile browser and the PC template returned to a desktop browser. Both are
// guest-accessible; no login state is used.
func ParseHTML(html []byte, sourceHint string) (*Parsed, error) {
	text := string(html)
	if sourceHint == "mobile" || sourceHint == "wap" {
		if p, err := parseWAP(html); err == nil {
			return p, nil
		}
		if p, err := parsePC(html); err == nil {
			return p, nil
		}
	}
	if strings.Contains(text, "klp-post") || strings.Contains(text, `class="klp-vstat"`) {
		if p, err := parsePC(html); err == nil {
			return p, nil
		}
	}
	if strings.Contains(text, "comiis_postlist") || strings.Contains(text, "comiis_attach") {
		if p, err := parseWAP(html); err == nil {
			return p, nil
		}
	}
	if p, err := parsePC(html); err == nil {
		return p, nil
	}
	if p, err := parseWAP(html); err == nil {
		return p, nil
	}
	return nil, fmt.Errorf("未找到可识别的帖子统计数据，页面模板可能已变化或当前不可公开访问")
}

func parsePC(html []byte) (*Parsed, error) {
	doc, err := goquery.NewDocumentFromReader(bytes.NewReader(html))
	if err != nil {
		return nil, err
	}
	out := &Parsed{Source: "desktop"}
	out.Title = cleanText(doc.Find("#thread_subject").First().Text())
	if out.Title == "" {
		out.Title = cleanText(doc.Find(`meta[property="og:title"]`).First().AttrOr("content", ""))
	}

	ld := parseLDJSON(doc)
	if out.Title == "" {
		out.Title = ld.headline
	}
	if out.Title == "" {
		out.Title = titleFromDocument(doc)
	}

	out.Views = parseCountElement(doc.Find(`.klp-vstat[title="查看"] .k-mono`).First().Text())
	out.Replies = parseCountElement(doc.Find(`.klp-vstat[title="回复"] .k-mono`).First().Text())
	if out.Views == nil {
		out.Views = ld.views
	}
	if out.Replies == nil {
		out.Replies = ld.replies
	}

	op := doc.Find(".klp-post-first").First()
	if op.Length() == 0 {
		op = doc.Find(`[id^="post_"]`).First()
	}
	if op.Length() > 0 {
		seen := map[int64]bool{}
		op.Find(`span[id^="attach_"]`).Each(func(_ int, span *goquery.Selection) {
			id, _ := span.Attr("id")
			aid, err := strconv.ParseInt(strings.TrimPrefix(id, "attach_"), 10, 64)
			if err != nil || aid <= 0 || seen[aid] {
				return
			}
			seen[aid] = true
			link := span.Find(`a[href*="mod=attachment"]`).First()
			filename := cleanText(link.Text())
			if filename == "" {
				filename = fmt.Sprintf("附件 %d", aid)
			}
			meta := cleanText(span.Find("em.xg1").First().Text())
			downloads, ok := parseDownloadCount(meta)
			if !ok {
				out.Warnings = append(out.Warnings, fmt.Sprintf("附件 %d 未显示下载次数", aid))
			}
			out.Attachments = append(out.Attachments, model.Attachment{
				AID:       aid,
				Filename:  filename,
				SizeText:  parseSizeText(meta),
				Downloads: downloads,
			})
		})
	}
	return finishParsed(out)
}

func parseWAP(html []byte) (*Parsed, error) {
	doc, err := goquery.NewDocumentFromReader(bytes.NewReader(html))
	if err != nil {
		return nil, err
	}
	out := &Parsed{Source: "mobile"}
	out.Title = cleanText(doc.Find(`meta[property="og:title"]`).First().AttrOr("content", ""))
	if out.Title == "" {
		out.Title = titleFromDocument(doc)
	}

	statsText := cleanText(doc.Find("span.f_c.y").First().Text())
	m := wapStatsPattern.FindStringSubmatch(statsText)
	if len(m) != 3 {
		m = wapStatsPattern.FindStringSubmatch(cleanText(doc.Text()))
	}
	if len(m) == 3 {
		out.Replies = parseCountText(m[1])
		out.Views = parseCountText(m[2])
	}

	// In the WAP template the original post sits in .comiis_postlist and the
	// replies follow the "全部评论" heading. Only attachments in the original
	// post count towards the thread's download totals.
	opHTML := string(html)
	if idx := strings.Index(opHTML, "<h2>全部评论"); idx >= 0 {
		opHTML = opHTML[:idx]
	}
	opDoc, err := goquery.NewDocumentFromReader(strings.NewReader(opHTML))
	if err != nil {
		return nil, err
	}
	seen := map[int64]bool{}
	opDoc.Find(".comiis_attach").Each(func(_ int, sel *goquery.Selection) {
		href, _ := sel.Find("a").First().Attr("href")
		aid, ok := aidFromAttachmentHref(href)
		if !ok {
			out.Warnings = append(out.Warnings, "发现一个无法识别附件 ID 的下载项，已跳过")
			return
		}
		if seen[aid] {
			return
		}
		seen[aid] = true
		filename := cleanText(sel.Find(".attach_tit span.f_ok").First().Text())
		if filename == "" {
			filename = fmt.Sprintf("附件 %d", aid)
		}
		meta := cleanText(sel.Find(".attach_size").First().Text())
		downloads, ok := parseDownloadCount(meta)
		if !ok {
			out.Warnings = append(out.Warnings, fmt.Sprintf("附件 %d 未显示下载次数", aid))
		}
		out.Attachments = append(out.Attachments, model.Attachment{
			AID:       aid,
			Filename:  filename,
			SizeText:  parseSizeText(meta),
			Downloads: downloads,
		})
	})
	return finishParsed(out)
}

func finishParsed(out *Parsed) (*Parsed, error) {
	if out.Views == nil && out.Replies == nil && len(out.Attachments) == 0 {
		return nil, fmt.Errorf("页面缺少浏览、回复和附件统计")
	}
	if len(out.Attachments) > 0 {
		for _, a := range out.Attachments {
			if a.Downloads == nil {
				out.Warnings = append(out.Warnings, "部分附件未显示下载次数，附件下载合计记为缺失")
				break
			}
		}
	}
	return out, nil
}

type ldResult struct {
	headline string
	views    *int64
	replies  *int64
}

func parseLDJSON(doc *goquery.Document) ldResult {
	var result ldResult
	doc.Find(`script[type="application/ld+json"]`).EachWithBreak(func(_ int, s *goquery.Selection) bool {
		var raw struct {
			Headline             string          `json:"headline"`
			InteractionStatistic json.RawMessage `json:"interactionStatistic"`
		}
		if json.Unmarshal([]byte(s.Text()), &raw) != nil {
			return true
		}
		if raw.Headline != "" {
			result.headline = cleanText(raw.Headline)
		}
		var items []struct {
			InteractionType      string          `json:"interactionType"`
			UserInteractionCount json.RawMessage `json:"userInteractionCount"`
		}
		if json.Unmarshal(raw.InteractionStatistic, &items) != nil {
			var one struct {
				InteractionType      string          `json:"interactionType"`
				UserInteractionCount json.RawMessage `json:"userInteractionCount"`
			}
			if json.Unmarshal(raw.InteractionStatistic, &one) == nil && one.InteractionType != "" {
				items = append(items, one)
			}
		}
		for _, item := range items {
			count := parseRawCount(item.UserInteractionCount)
			switch {
			case strings.Contains(item.InteractionType, "ViewAction"):
				result.views = count
			case strings.Contains(item.InteractionType, "CommentAction"):
				result.replies = count
			}
		}
		return false
	})
	return result
}

func parseRawCount(raw json.RawMessage) *int64 {
	if len(raw) == 0 {
		return nil
	}
	text := strings.TrimSpace(string(raw))
	if strings.HasPrefix(text, `"`) {
		var s string
		if json.Unmarshal(raw, &s) != nil {
			return nil
		}
		return parseCountText(s)
	}
	if n, err := strconv.ParseInt(text, 10, 64); err == nil {
		return &n
	}
	return nil
}

func titleFromDocument(doc *goquery.Document) string {
	title := cleanText(doc.Find("title").First().Text())
	if idx := strings.Index(title, " - "); idx > 0 {
		title = title[:idx]
	}
	return strings.TrimSpace(title)
}

func cleanText(s string) string {
	s = strings.ReplaceAll(s, "\u00a0", " ")
	s = strings.ReplaceAll(s, "\u200b", "")
	return strings.Join(strings.Fields(s), " ")
}

func parseCountText(text string) *int64 {
	text = cleanText(text)
	if !plainCountPattern.MatchString(text) {
		return nil
	}
	n, err := strconv.ParseInt(strings.ReplaceAll(text, ",", ""), 10, 64)
	if err != nil || n < 0 {
		return nil
	}
	return &n
}

func parseCountElement(text string) *int64 {
	text = cleanText(text)
	if text == "" {
		return nil
	}
	return parseCountText(text)
}

func parseDownloadCount(meta string) (*int64, bool) {
	m := downloadCountPattern.FindStringSubmatch(cleanText(meta))
	if len(m) < 2 {
		return nil, false
	}
	n, err := strconv.ParseInt(strings.ReplaceAll(m[1], ",", ""), 10, 64)
	if err != nil || n < 0 {
		return nil, false
	}
	if len(m) == 3 && m[2] == "万" {
		n *= 10000
	}
	return &n, true
}

func parseSizeText(meta string) string {
	return sizePattern.FindString(cleanText(meta))
}

func aidFromAttachmentHref(href string) (int64, bool) {
	href = strings.ReplaceAll(href, "&amp;", "&")
	idx := strings.Index(href, "aid=")
	if idx < 0 {
		return 0, false
	}
	rest := href[idx+4:]
	if end := strings.IndexAny(rest, "&#"); end >= 0 {
		rest = rest[:end]
	}
	if unescaped, err := url.QueryUnescape(rest); err == nil {
		rest = unescaped
	}
	decoded, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(rest, "="))
	if err != nil {
		decoded, err = base64.StdEncoding.DecodeString(rest)
	}
	if err != nil {
		return 0, false
	}
	first := strings.SplitN(string(decoded), "|", 2)[0]
	aid, err := strconv.ParseInt(first, 10, 64)
	if err != nil || aid <= 0 {
		return 0, false
	}
	return aid, true
}
