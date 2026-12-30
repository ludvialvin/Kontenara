// Template prompt bawaan untuk generator konten, serta helper SEO.
package provider

import (
	"regexp"
	"strings"
)

// Templates adalah daftar prompt template yang dapat dipilih di form konten.
func Templates() []Template {
	return []Template{
		{
			Key: "blog_post", NameEN: "Blog post", NameID: "Artikel blog",
			Format: "blog", Tone: "professional",
			Prompt: "Write a practical, well-structured blog post focused on the search intent of the topic. Include a compelling hook, 3-5 H2 sections with actionable advice, examples, and a clear takeaway.",
		},
		{
			Key: "news_article", NameEN: "News article", NameID: "Artikel berita",
			Format: "news", Tone: "informative",
			Prompt: "Write a balanced news article in inverted-pyramid style: lead with the 5W1H, add context, include supporting details and end with what happens next. Do not invent quotes or statistics; if uncertain, phrase carefully.",
		},
		{
			Key: "product_review", NameEN: "Product review", NameID: "Ulasan produk",
			Format: "article", Tone: "professional",
			Prompt: "Write an honest product review with an overview, key specifications, pros and cons, comparison with alternatives, who should buy it, and a verdict with a rating out of 10.",
		},
		{
			Key: "seo_outline", NameEN: "SEO outline", NameID: "Kerangka SEO",
			Format: "blog", Tone: "informative",
			Prompt: "Create an SEO content brief and outline: suggested title, meta description, primary and secondary keywords, H2/H3 outline, questions to answer (FAQ), internal linking ideas, and target word count.",
		},
		{
			Key: "social_caption", NameEN: "Social caption", NameID: "Caption sosial media",
			Format: "article", Tone: "casual",
			Prompt: "Write three short social media captions for the topic (one hook-based, one story-based, one question-based) with emojis and relevant hashtags.",
		},
		{
			Key: "how_to_guide", NameEN: "How-to guide", NameID: "Panduan langkah demi langkah",
			Format: "article", Tone: "informative",
			Prompt: "Write a step-by-step how-to guide: prerequisites, numbered steps with expected results, troubleshooting tips for common mistakes, and a closing checklist.",
		},
		{
			Key: "list_post", NameEN: "Listicle", NameID: "Artikel daftar",
			Format: "blog", Tone: "casual",
			Prompt: "Write an engaging numbered listicle post. Give each item a bold heading, a short explanation, and a concrete tip or example.",
		},
		{
			Key: "translate_refine", NameEN: "Translate & refine", NameID: "Terjemahkan & perbaiki",
			Format: "article", Tone: "professional",
			Prompt: "Rewrite the given text in the requested language, improving clarity, grammar, and flow while keeping the meaning, facts, and structure intact.",
		},
	}
}

// Template adalah template prompt.
type Template struct {
	Key    string `json:"key"`
	NameEN string `json:"name_en"`
	NameID string `json:"name_id"`
	Format string `json:"format"`
	Tone   string `json:"tone"`
	Prompt string `json:"prompt"`
}

// FindTemplate mencari template berdasarkan kunci.
func FindTemplate(key string) (Template, bool) {
	for _, t := range Templates() {
		if t.Key == key {
			return t, true
		}
	}
	return Template{}, false
}

// SEO adalah metadata SEO yang disarankan.
type SEO struct {
	MetaTitle string
	MetaDesc  string
	Keywords  []string
}

var (
	reHeading = regexp.MustCompile(`^#{1,6}\s+(.+)$`)
	reMarkup  = regexp.MustCompile(`[#*_` + "`" + `>\[\]()]`)
	reSpace   = regexp.MustCompile(`\s+`)
)

// SuggestSEO membuat saran meta title, meta description, dan kata kunci dari
// judul dan isi artikel (heuristik deterministik, tanpa panggilan API).
func SuggestSEO(title, body string) SEO {
	title = strings.TrimSpace(title)
	if title == "" {
		title = extractTitle(body)
	}
	metaTitle := truncateRunes(cleanText(title), 60)
	plain := plainText(body)
	desc := truncateRunes(firstSentences(plain, 2), 155)
	keywords := extractKeywords(title+" "+firstHeadingText(body), plain, 8)
	return SEO{MetaTitle: metaTitle, MetaDesc: desc, Keywords: keywords}
}

func extractTitle(body string) string {
	for _, line := range strings.Split(body, "\n") {
		if m := reHeading.FindStringSubmatch(strings.TrimSpace(line)); m != nil {
			return strings.TrimSpace(m[1])
		}
	}
	return ""
}

func firstHeadingText(body string) string {
	var parts []string
	for _, line := range strings.Split(body, "\n") {
		if m := reHeading.FindStringSubmatch(strings.TrimSpace(line)); m != nil {
			parts = append(parts, m[1])
		}
	}
	return strings.Join(parts, " ")
}

func plainText(body string) string {
	lines := strings.Split(body, "\n")
	var out []string
	for _, l := range lines {
		l = strings.TrimSpace(l)
		if l == "" || strings.HasPrefix(l, "```") || strings.HasPrefix(l, "|") {
			continue
		}
		l = reHeading.ReplaceAllString(l, "$1")
		l = strings.TrimLeft(l, "-*+ ")
		l = reMarkup.ReplaceAllString(l, "")
		if l != "" {
			out = append(out, l)
		}
	}
	return reSpace.ReplaceAllString(strings.Join(out, " "), " ")
}

func firstSentences(text string, n int) string {
	var b strings.Builder
	count := 0
	for _, r := range text {
		b.WriteRune(r)
		if r == '.' || r == '!' || r == '?' {
			count++
			if count >= n {
				break
			}
		}
	}
	return strings.TrimSpace(b.String())
}

func cleanText(s string) string {
	return reSpace.ReplaceAllString(reMarkup.ReplaceAllString(s, ""), " ")
}

func truncateRunes(s string, n int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= n {
		return string(r)
	}
	return strings.TrimSpace(string(r[:n-1])) + "…"
}

// extractKeywords menghasilkan kata kunci sederhana: kata bermakna paling
// sering muncul (tanpa stopword bahasa Inggris/Indonesia).
func extractKeywords(seed, text string, limit int) []string {
	stop := map[string]bool{
		"yang": true, "dan": true, "di": true, "ke": true, "dari": true, "untuk": true, "dengan": true,
		"the": true, "and": true, "for": true, "with": true, "that": true, "this": true, "from": true,
		"are": true, "was": true, "were": true, "have": true, "has": true, "not": true, "but": true,
		"you": true, "your": true, "can": true, "will": true, "into": true, "about": true, "their": true,
		"they": true, "there": true, "what": true, "when": true, "how": true, "why": true, "also": true,
		"akan": true, "dapat": true, "pada": true, "ini": true, "itu": true, "atau": true, "dalam": true,
		"adalah": true, "sebagai": true, "lebih": true, "tidak": true, "jika": true, "maka": true, "nya": true,
	}
	freq := map[string]int{}
	order := []string{}
	add := func(s string, w int) {
		for _, f := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
			return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r >= 0x00c0 && r <= 0x024f)
		}) {
			if len([]rune(f)) < 4 || stop[f] {
				continue
			}
			if _, seen := freq[f]; !seen {
				order = append(order, f)
			}
			freq[f] += w
		}
	}
	add(seed, 3)
	add(text, 1)
	type kv struct {
		k string
		v int
	}
	var list []kv
	for _, k := range order {
		list = append(list, kv{k, freq[k]})
	}
	// sort desc freq, stable by first appearance
	for i := 1; i < len(list); i++ {
		for j := i; j > 0 && (list[j].v > list[j-1].v || (list[j].v == list[j-1].v && false)); j-- {
			list[j], list[j-1] = list[j-1], list[j]
		}
	}
	out := []string{}
	for _, e := range list {
		if len(out) >= limit {
			break
		}
		out = append(out, e.k)
	}
	return out
}
