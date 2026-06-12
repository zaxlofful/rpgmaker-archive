package crawler

import (
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/PuerkitoBio/goquery"
)

const AllowedHost = "forums.rpgmakerweb.com"

var (
	threadRe     = regexp.MustCompile(`^/threads/[^/]+\.(\d+)/?$`)
	threadPageRe = regexp.MustCompile(`^/threads/[^/]+\.(\d+)/page-(\d+)/?$`)
	attachmentRe = regexp.MustCompile(`^/attachments/[^/]+\.(\d+)/?$`)
	forumRe      = regexp.MustCompile(`^/forums/[^/]+\.(\d+)/?$`)
	forumPageRe  = regexp.MustCompile(`^/forums/[^/]+\.(\d+)/page-(\d+)/?$`)
	categoryRe   = regexp.MustCompile(`^/categories/[^/]+\.(\d+)/?$`)
	memberRe     = regexp.MustCompile(`^/members/[^/]+\.(\d+)/?$`)
)

type URLMeta struct {
	Type     string
	Priority int
}

func Normalize(rawHref string, base *url.URL) (string, bool) {
	u, err := url.Parse(strings.TrimSpace(rawHref))
	if err != nil {
		return "", false
	}
	if base != nil {
		u = base.ResolveReference(u)
	}
	u.Fragment = ""
	u.RawQuery = ""
	u.ForceQuery = false
	if !strings.EqualFold(u.Hostname(), AllowedHost) {
		return "", false
	}
	u.Scheme = "https"
	return u.String(), true
}

func Classify(raw string) (URLMeta, bool) {
	u, err := url.Parse(raw)
	if err != nil {
		return URLMeta{}, false
	}
	p := u.EscapedPath()
	switch {
	case threadRe.MatchString(p), threadPageRe.MatchString(p):
		return URLMeta{Type: "thread", Priority: 1}, true
	case attachmentRe.MatchString(p):
		return URLMeta{Type: "attachment", Priority: 1}, true
	case forumRe.MatchString(p), forumPageRe.MatchString(p):
		return URLMeta{Type: "forum", Priority: 2}, true
	case categoryRe.MatchString(p):
		return URLMeta{Type: "category", Priority: 2}, true
	case memberRe.MatchString(p):
		return URLMeta{Type: "member", Priority: 3}, true
	default:
		return URLMeta{}, false
	}
}

func IsPageVariant(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	p := u.EscapedPath()
	return threadPageRe.MatchString(p) || forumPageRe.MatchString(p)
}

func BuildPageURL(raw string, page int) string {
	u, err := url.Parse(raw)
	if err != nil || page <= 1 {
		return raw
	}
	trimmed := strings.TrimSuffix(u.Path, "/")
	u.Path = trimmed + "/page-" + strconv.Itoa(page)
	return u.String()
}

func ExtractLastPage(doc *goquery.Document) int {
	lastPage := 1
	doc.Find("[data-last-page]").Each(func(_ int, s *goquery.Selection) {
		if v, ok := s.Attr("data-last-page"); ok {
			if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && n > lastPage {
				lastPage = n
			}
		}
	})

	lastLiText := strings.TrimSpace(doc.Find(".pageNav-main li").Last().Text())
	if n, err := strconv.Atoi(lastLiText); err == nil && n > lastPage {
		lastPage = n
	}

	doc.Find("input.pageNav-jump[max]").Each(func(_ int, s *goquery.Selection) {
		if v, ok := s.Attr("max"); ok {
			if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && n > lastPage {
				lastPage = n
			}
		}
	})

	return lastPage
}
