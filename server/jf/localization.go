// Localization: port of Emby.Server.Implementations/Localization/
// LocalizationManager.cs with its data (Core/*.json, Ratings/*.json,
// countries.json, iso6392.txt) embedded from upstream.
//
// Cross-package API (stable):
//
//	jf.LocalizedString(phrase, culture string) string   "" culture = server UICulture
//	jf.GetRatingScore(rating, countryCode string) *RatingScore
//	jf.FindLanguageInfo(language string) *CultureDto
//	jf.Cultures() []CultureDto
package jf

import (
	"embed"
	"encoding/json"
	"sort"
	"strconv"
	"strings"
	"sync"
)

//go:embed locdata
var locFS embed.FS

// CultureDto ports MediaBrowser.Model/Globalization/CultureDto.cs.
type CultureDto struct {
	Name                        string   `json:"Name"`
	DisplayName                 string   `json:"DisplayName"`
	TwoLetterISOLanguageName    string   `json:"TwoLetterISOLanguageName"`
	ThreeLetterISOLanguageName  *string  `json:"ThreeLetterISOLanguageName,omitempty"`
	ThreeLetterISOLanguageNames []string `json:"ThreeLetterISOLanguageNames"`
}

// CountryInfo ports MediaBrowser.Model/Globalization/CountryInfo.cs.
type CountryInfo struct {
	Name                     string `json:"Name"`
	DisplayName              string `json:"DisplayName"`
	TwoLetterISORegionName   string `json:"TwoLetterISORegionName"`
	ThreeLetterISORegionName string `json:"ThreeLetterISORegionName"`
}

// RatingScore ports ParentalRatingScore.
type RatingScore struct {
	Score    int  `json:"Score"`
	SubScore *int `json:"SubScore,omitempty"`
}

// ParentalRating ports MediaBrowser.Model/Entities/ParentalRating.cs.
type ParentalRating struct {
	Name        string       `json:"Name"`
	Value       *int         `json:"Value,omitempty"`
	RatingScore *RatingScore `json:"RatingScore,omitempty"`
}

// LocalizationOption ports MediaBrowser.Model/Globalization/LocalizationOption.cs.
type LocalizationOption struct {
	Name  string `json:"Name"`
	Value string `json:"Value"`
}

var (
	locOnce     sync.Once
	cultures    []CultureDto
	ratings     map[string]map[string]*RatingScore
	ratingOrder map[string][]string
	dictMu      sync.Mutex
	dicts       = map[string]map[string]string{}
)

func loadLocalization() {
	locOnce.Do(func() {
		data, _ := locFS.ReadFile("locdata/iso6392.txt")
		for _, line := range strings.Split(string(data), "\n") {
			line = strings.TrimRight(line, "\r")
			if strings.TrimSpace(line) == "" {
				continue
			}
			p := strings.Split(line, "|")
			if len(p) != 5 || strings.TrimSpace(p[3]) == "" || strings.TrimSpace(p[2]) == "" {
				continue
			}
			name := p[3]
			if strings.Contains(p[2], "-") {
				name = p[2]
			}
			three := []string{p[0]}
			if strings.TrimSpace(p[1]) != "" {
				three = []string{p[0], p[1]}
			}
			first := three[0]
			cultures = append(cultures, CultureDto{Name: name, DisplayName: p[3], TwoLetterISOLanguageName: p[2],
				ThreeLetterISOLanguageName: &first, ThreeLetterISOLanguageNames: three})
		}
		ratings = map[string]map[string]*RatingScore{}
		ratingOrder = map[string][]string{}
		entries, _ := locFS.ReadDir("locdata/Ratings")
		for _, e := range entries {
			raw, _ := locFS.ReadFile("locdata/Ratings/" + e.Name())
			var sys struct {
				CountryCode string `json:"countryCode"`
				Ratings     []struct {
					RatingStrings []string     `json:"ratingStrings"`
					RatingScore   *RatingScore `json:"ratingScore"`
				} `json:"ratings"`
			}
			if json.Unmarshal(raw, &sys) != nil || sys.Ratings == nil {
				continue
			}
			m := map[string]*RatingScore{}
			for _, r := range sys.Ratings {
				for _, s := range r.RatingStrings {
					if _, seen := m[s]; !seen {
						ratingOrder[sys.CountryCode] = append(ratingOrder[sys.CountryCode], s)
					}
					m[s] = r.RatingScore
				}
			}
			ratings[sys.CountryCode] = m
		}
	})
}

// Cultures is GetCultures (all entries, upstream order).
func Cultures() []CultureDto { loadLocalization(); return cultures }

// Countries is GetCountries.
func Countries() []CountryInfo {
	raw, _ := locFS.ReadFile("locdata/countries.json")
	var out []CountryInfo
	_ = json.Unmarshal(raw, &out)
	return out
}

// FindLanguageInfo is LocalizationManager.FindLanguageInfo.
func FindLanguageInfo(lang string) *CultureDto {
	if lang == "" {
		return nil
	}
	for i := range Cultures() {
		c := &cultures[i]
		if strings.EqualFold(lang, c.DisplayName) || strings.EqualFold(lang, c.Name) || strings.EqualFold(lang, c.TwoLetterISOLanguageName) {
			return c
		}
		for _, t := range c.ThreeLetterISOLanguageNames {
			if strings.EqualFold(lang, t) {
				return c
			}
		}
	}
	return nil
}

func ratingsFor(country string) map[string]*RatingScore {
	loadLocalization()
	if country == "" {
		country = ServerConfig().MetadataCountryCode
	}
	return ratings[strings.ToLower(country)]
}

func lookupRating(m map[string]*RatingScore, rating string) (*RatingScore, bool) {
	if v, ok := m[rating]; ok {
		return v, true
	}
	for name, v := range m {
		if strings.EqualFold(name, rating) {
			return v, true
		}
	}
	return nil, false
}

// ParentalRatings is GetParentalRatings for the server's country.
func ParentalRatings() []ParentalRating {
	loadLocalization()
	country := strings.ToLower(ServerConfig().MetadataCountryCode)
	var out []ParentalRating
	m := ratings[country]
	for _, name := range ratingOrder[country] {
		s := m[name]
		pr := ParentalRating{Name: name, RatingScore: s}
		if s != nil {
			v := s.Score
			pr.Value = &v
		}
		out = append(out, pr)
	}
	has := func(f func(*RatingScore) bool) bool {
		for _, r := range out {
			if f(r.RatingScore) {
				return true
			}
		}
		return false
	}
	add := func(name string, score int) {
		v := score
		out = append(out, ParentalRating{Name: name, Value: &v, RatingScore: &RatingScore{Score: score}})
	}
	if !has(func(s *RatingScore) bool { return s == nil }) {
		out = append(out, ParentalRating{Name: "Unrated"})
	}
	for _, x := range []struct {
		n string
		s int
	}{{"Approved", 0}, {"10", 10}, {"13", 13}, {"14", 14}} {
		if !has(func(s *RatingScore) bool { return s != nil && s.Score == x.s }) {
			add(x.n, x.s)
		}
	}
	if !has(func(s *RatingScore) bool { return s != nil && s.Score >= 21 }) {
		add("21", 21)
	}
	if !has(func(s *RatingScore) bool { return s != nil && s.Score == 1000 }) {
		add("XXX", 1000)
	}
	if !has(func(s *RatingScore) bool { return s != nil && s.Score == 1001 }) {
		add("Banned", 1001)
	}
	key := func(r ParentalRating) (int, int, int) {
		if r.RatingScore == nil {
			return 0, 0, 0 // null sorts first in OrderBy
		}
		sub := 0
		hasSub := 0
		if r.RatingScore.SubScore != nil {
			sub, hasSub = *r.RatingScore.SubScore, 1
		}
		return 1, r.RatingScore.Score, hasSub*1_000_000 + sub
	}
	sort.SliceStable(out, func(i, j int) bool {
		a1, a2, a3 := key(out[i])
		b1, b2, b3 := key(out[j])
		if a1 != b1 {
			return a1 < b1
		}
		if a2 != b2 {
			return a2 < b2
		}
		return a3 < b3
	})
	return out
}

var unratedValues = []string{"n/a", "unrated", "not rated", "nr"}

// GetRatingScore is LocalizationManager.GetRatingScore (nil = unrated/unknown).
func GetRatingScore(rating, countryCode string) *RatingScore {
	if rating == "" {
		return nil
	}
	for _, u := range unratedValues {
		if strings.EqualFold(rating, u) {
			return nil
		}
	}
	if score := singleRating(rating, countryCode); score != nil {
		return score
	}
	if strings.Contains(rating, "/") {
		for _, part := range strings.Split(rating, "/") {
			if score := singleRating(strings.TrimSpace(part), countryCode); score != nil {
				return score
			}
		}
	}
	return nil
}

func ageRating(value string) *RatingScore {
	n, err := strconv.ParseInt(strings.TrimRight(strings.TrimLeft(strings.TrimSpace(value), "-"), "+"), 10, 32)
	if err != nil || n < 0 {
		return nil
	}
	return &RatingScore{Score: int(n)}
}

func singleRating(rating, country string) *RatingScore {
	for rating != "" {
		for _, u := range unratedValues {
			if strings.EqualFold(rating, u) {
				return nil
			}
		}
		if score := ageRating(rating); score != nil {
			return score
		}
		for _, p := range []string{"Rated :", "Rated:", "Rated "} {
			rating = replaceFold(rating, p, "")
		}
		rating = strings.TrimSpace(rating)
		local := ratingsFor(country)
		if v, ok := lookupRating(local, rating); ok {
			return v
		}
		if country != "" && len(rating) > len(country) && strings.EqualFold(rating[:len(country)], country) && strings.ContainsRune(":-", rune(rating[len(country)])) {
			if v, ok := lookupRating(local, strings.TrimSpace(rating[len(country)+1:])); ok {
				return v
			}
		}
		if v, ok := lookupRating(ratings["us"], rating); ok {
			return v
		}
		countries := make([]string, 0, len(ratings))
		for c := range ratings {
			countries = append(countries, c)
		}
		sort.Strings(countries)
		for _, c := range countries {
			if v, ok := lookupRating(ratings[c], rating); ok {
				return v
			}
		}
		if strings.Contains(rating, "/") {
			return nil
		}
		left, right, ok := strings.Cut(rating, ":")
		if !ok {
			left, right, ok = strings.Cut(rating, "-")
		}
		if !ok {
			return nil
		}
		country = strings.ToLower(strings.TrimSpace(left))
		rating = strings.TrimSpace(right)
		if ratings[country] == nil {
			if lang := FindLanguageInfo(country); lang != nil {
				country = lang.TwoLetterISOLanguageName
			} else {
				country = ""
			}
		}
		if m := ratings[country]; m != nil && country != "" {
			if v, ok := lookupRating(m, rating); ok {
				return v
			}
			return ageRating(rating)
		}
	}
	return nil
}

func replaceFold(s, old, new string) string {
	for {
		i := strings.Index(strings.ToLower(s), strings.ToLower(old))
		if i < 0 {
			return s
		}
		s = s[:i] + new + s[i+len(old):]
	}
}

func resourceFilename(culture string) string {
	parts := strings.Split(culture, "-")
	if len(parts) == 2 {
		return strings.ToLower(parts[0]) + "-" + strings.ToUpper(parts[1]) + ".json"
	}
	return strings.ToLower(culture) + ".json"
}

func copyInto(d map[string]string, name string) {
	raw, err := locFS.ReadFile("locdata/Core/" + name)
	if err != nil {
		return
	}
	var m map[string]string
	if json.Unmarshal(raw, &m) == nil {
		for k, v := range m {
			d[strings.ToLower(k)] = v
		}
	}
}

// LocalizedString is LocalizationManager.GetLocalizedString.
func LocalizedString(phrase, culture string) string {
	if culture == "" {
		culture = ServerConfig().UICulture
	}
	if culture == "" {
		culture = "en-US"
	}
	dictMu.Lock()
	d := dicts[culture]
	if d == nil {
		d = map[string]string{}
		copyInto(d, "en-US.json")
		copyInto(d, resourceFilename(culture))
		dicts[culture] = d
	}
	dictMu.Unlock()
	if v, ok := d[strings.ToLower(phrase)]; ok {
		return v
	}
	return phrase
}

// LocalizationOptions is GetLocalizationOptions.
func LocalizationOptions() []LocalizationOption {
	pairs := [][2]string{{"Afrikaans", "af"}, {"العربية", "ar"}, {"Беларуская", "be"}, {"Български", "bg-BG"}, {"বাংলা (বাংলাদেশ)", "bn"},
		{"Català", "ca"}, {"Čeština", "cs"}, {"Cymraeg", "cy"}, {"Dansk", "da"}, {"Deutsch", "de"}, {"English (United Kingdom)", "en-GB"},
		{"English", "en-US"}, {"Ελληνικά", "el"}, {"Esperanto", "eo"}, {"Español", "es"}, {"Español americano", "es_419"},
		{"Español (Argentina)", "es-AR"}, {"Español (Dominicana)", "es_DO"}, {"Español (México)", "es-MX"}, {"Eesti", "et"},
		{"Basque", "eu"}, {"فارسی", "fa"}, {"Suomi", "fi"}, {"Filipino", "fil"}, {"Français", "fr"}, {"Français (Canada)", "fr-CA"},
		{"Galego", "gl"}, {"Schwiizerdütsch", "gsw"}, {"עִבְרִית", "he"}, {"हिन्दी", "hi"}, {"Hrvatski", "hr"}, {"Magyar", "hu"},
		{"Bahasa Indonesia", "id"}, {"Íslenska", "is"}, {"Italiano", "it"}, {"日本語", "ja"}, {"Qazaqşa", "kk"}, {"한국어", "ko"},
		{"Lietuvių", "lt"}, {"Latviešu", "lv"}, {"Македонски", "mk"}, {"മലയാളം", "ml"}, {"मराठी", "mr"}, {"Bahasa Melayu", "ms"},
		{"Norsk bokmål", "nb"}, {"नेपाली", "ne"}, {"Nederlands", "nl"}, {"Norsk nynorsk", "nn"}, {"ਪੰਜਾਬੀ", "pa"}, {"Polski", "pl"},
		{"Pirate", "pr"}, {"Português", "pt"}, {"Português (Brasil)", "pt-BR"}, {"Português (Portugal)", "pt-PT"}, {"Românește", "ro"},
		{"Русский", "ru"}, {"Slovenčina", "sk"}, {"Slovenščina", "sl-SI"}, {"Shqip", "sq"}, {"Српски", "sr"}, {"Svenska", "sv"},
		{"தமிழ்", "ta"}, {"తెలుగు", "te"}, {"ภาษาไทย", "th"}, {"Türkçe", "tr"}, {"Українська", "uk"}, {"اُردُو", "ur_PK"},
		{"Tiếng Việt", "vi"}, {"汉语 (简体字)", "zh-CN"}, {"漢語 (繁體字)", "zh-TW"}, {"廣東話 (香港)", "zh-HK"}}
	out := make([]LocalizationOption, len(pairs))
	for i, p := range pairs {
		out[i] = LocalizationOption{Name: p[0], Value: p[1]}
	}
	return out
}
