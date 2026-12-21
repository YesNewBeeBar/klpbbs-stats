package forum

import (
	"strings"
	"testing"
)

const pcFixture = `<!doctype html><html><head>
<title>测试帖子 - 版块 - 论坛</title>
<script type="application/ld+json">{"headline":"JSON-LD 标题","interactionStatistic":[{"interactionType":"https://schema.org/CommentAction","userInteractionCount":999},{"interactionType":"https://schema.org/ViewAction","userInteractionCount":9999}]}</script>
</head><body>
<span id="thread_subject">测试帖子</span>
<span class="klp-vstat" title="查看"><span class="k-mono">1,234</span></span>
<span class="klp-vstat" title="回复"><span class="k-mono">56</span></span>
<div id="post_1" class="klp-post klp-post-first">
  <span id="attach_101"><a href="forum.php?mod=attachment&aid=abc">file-one.zip</a><em class="xg1">(1.50 MB, 下载次数: 1,200)</em></span>
  <span id="attach_102"><a href="forum.php?mod=attachment&aid=def">file-two.mcaddon</a><em class="xg1">(2.00 MB, 下载次数: 30)</em></span>
  <div class="spoiler" style="display:none"><span id="attach_104"><a href="forum.php?mod=attachment&aid=ghi">hidden.mcpack</a><em class="xg1">(512 KB, 下载次数: 0)</em></span></div>
  <img id="aimg_103" src="x.png"><div class="tip"><p><strong>image.png</strong><em class="xg1">(1 MB, 下载次数: 999)</em></p></div>
</div>
<div id="post_2" class="klp-post"><span id="attach_201"><a href="forum.php?mod=attachment&aid=reply">reply.zip</a><em class="xg1">(1 MB, 下载次数: 777)</em></span></div>
</body></html>`

const pcMissingCountFixture = `<!doctype html><html><head><title>缺失测试</title></head><body>
<span class="klp-vstat" title="查看"><span class="k-mono">100</span></span>
<span class="klp-vstat" title="回复"><span class="k-mono">2</span></span>
<div class="klp-post-first">
  <span id="attach_301"><a href="forum.php?mod=attachment&aid=one">one.zip</a><em class="xg1">(1 MB, 下载次数: 10)</em></span>
  <span id="attach_302"><a href="forum.php?mod=attachment&aid=two">two.zip</a><em class="xg1">(2 MB)</em></span>
</div></body></html>`

const wapFixture = `<!doctype html><html><head>
<meta property="og:title" content="WAP 测试帖" />
<title>WAP 测试帖 - 版块 - 论坛</title></head><body>
<span class="f_c y">20908回复&nbsp;&nbsp;&nbsp;1085644阅读</span>
<div class="comiis_postlist">
  <div class="comiis_attach"><a href="forum.php?mod=attachment&amp;aid=MjU1NzY5fDg0Y2Q3NTUyfDE3OTc4NDQwOTR8MHwyODAxMw%3D%3D&amp;mobile=2">
    <p class="attach_tit"><span class="f_ok">Stone.mcaddon</span><em class="f_d">7 天前上传</em></p>
    <p class="attach_size f_c">3.79 MB , 下载次数: 25931</p></a></div>
  <div class="comiis_attach"><a href="forum.php?mod=attachment&amp;aid=NTA3MTY5fDQ0NGY3MTI5fDE3OTc4NDQwOTR8MHwyODAxMw%3D%3D&amp;mobile=2">
    <p class="attach_tit"><span class="f_ok">Compat.mcpack</span></p>
    <p class="attach_size f_c">819.62 KB , 下载次数: 396</p></a></div>
</div>
<h2>全部评论<span class="f_d">20908</span></h2>
<div class="comiis_postli"><div class="comiis_attach"><a href="forum.php?mod=attachment&amp;aid=NjU0MzIxfGFiY3xkZWZ8MHwx&amp;mobile=2"><p class="attach_tit"><span class="f_ok">reply.mcaddon</span></p><p class="attach_size f_c">1 MB , 下载次数: 777</p></a></div></div>
</body></html>`

func TestParsePC(t *testing.T) {
	p, err := ParseHTML([]byte(pcFixture), "desktop")
	if err != nil {
		t.Fatalf("ParseHTML: %v", err)
	}
	if p.Source != "desktop" {
		t.Fatalf("source = %q", p.Source)
	}
	if p.Title != "测试帖子" {
		t.Fatalf("title = %q", p.Title)
	}
	if p.Views == nil || *p.Views != 1234 {
		t.Fatalf("views = %v", p.Views)
	}
	if p.Replies == nil || *p.Replies != 56 {
		t.Fatalf("replies = %v", p.Replies)
	}
	if len(p.Attachments) != 3 {
		t.Fatalf("attachments = %d, want 3", len(p.Attachments))
	}
	if p.Attachments[0].AID != 101 || p.Attachments[0].Filename != "file-one.zip" || p.Attachments[0].SizeText != "1.50 MB" {
		t.Fatalf("unexpected first attachment: %+v", p.Attachments[0])
	}
	if p.Attachments[2].AID != 104 || p.Attachments[2].Downloads == nil || *p.Attachments[2].Downloads != 0 {
		t.Fatalf("spoiler attachment not parsed correctly: %+v", p.Attachments[2])
	}
	total := p.DownloadsTotal()
	if total == nil || *total != 1230 {
		t.Fatalf("downloads total = %v, want 1230", total)
	}
}

func TestParsePCMissingAttachmentCount(t *testing.T) {
	p, err := ParseHTML([]byte(pcMissingCountFixture), "desktop")
	if err != nil {
		t.Fatalf("ParseHTML: %v", err)
	}
	if p.Attachments[1].Downloads != nil {
		t.Fatalf("missing download count should stay nil: %+v", p.Attachments[1])
	}
	if p.DownloadsTotal() != nil {
		t.Fatalf("downloads total should be missing when any attachment count is missing")
	}
	if len(p.Warnings) == 0 {
		t.Fatalf("expected a warning for the missing count")
	}
}

func TestParseWAP(t *testing.T) {
	p, err := ParseHTML([]byte(wapFixture), "mobile")
	if err != nil {
		t.Fatalf("ParseHTML: %v", err)
	}
	if p.Source != "mobile" {
		t.Fatalf("source = %q", p.Source)
	}
	if p.Title != "WAP 测试帖" {
		t.Fatalf("title = %q", p.Title)
	}
	if p.Views == nil || *p.Views != 1085644 || p.Replies == nil || *p.Replies != 20908 {
		t.Fatalf("stats = %v / %v", p.Views, p.Replies)
	}
	if len(p.Attachments) != 2 {
		t.Fatalf("attachments = %d, want 2 (reply attachment must be excluded)", len(p.Attachments))
	}
	if p.Attachments[0].AID != 255769 || *p.Attachments[0].Downloads != 25931 {
		t.Fatalf("first attachment = %+v", p.Attachments[0])
	}
	if p.Attachments[1].AID != 507169 || *p.Attachments[1].Downloads != 396 {
		t.Fatalf("second attachment = %+v", p.Attachments[1])
	}
	total := p.DownloadsTotal()
	if total == nil || *total != 26327 {
		t.Fatalf("downloads total = %v, want 26327", total)
	}
}

func TestParseHTMLRejectsUnrecognizedPage(t *testing.T) {
	if _, err := ParseHTML([]byte("<html><body>请登录后查看</body></html>"), "mobile"); err == nil {
		t.Fatalf("expected error for page without statistics")
	}
}

func TestParseHTMLFallsBackToPCWhenHintIsMobile(t *testing.T) {
	p, err := ParseHTML([]byte(pcFixture), "mobile")
	if err != nil {
		t.Fatalf("ParseHTML: %v", err)
	}
	if p.Source != "desktop" || !strings.Contains(p.Title, "测试") {
		t.Fatalf("unexpected fallback result: %+v", p)
	}
}
