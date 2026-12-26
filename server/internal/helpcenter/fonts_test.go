package helpcenter

import (
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/colliedesk/colliedesk/server/internal/domain"
)

const (
	latinLetters    = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ"
	headingSigns    = " \u00a00123456789.,:;!?-–—…()[]/&%+=#@*'\"’‘“”«»„€$£©®™°·"
	russianLetters  = "абвгдеёжзийклмнопрстуфхцчшщъыьэюяАБВГДЕЁЖЗИЙКЛМНОПРСТУФХЦЧШЩЪЫЬЭЮЯ"
	ukrainianUnique = "абвгґдеєжзиіїйклмнопрстуфхцчшщьюяАБВГҐДЕЄЖЗИІЇЙКЛМНОПРСТУФХЦЧШЩЬЮЯ"
	// Every letter of the Vietnamese alphabet with each of its tone marks.
	vietnameseLetters = "aàảãáạăằẳẵắặâầẩẫấậbcdđeèẻẽéẹêềểễếệghiìỉĩíịklmnoòỏõóọôồổỗốộơờởỡớợpqrstuùủũúụưừửữứựvxyỳỷỹýỵ" +
		"AÀẢÃÁẠĂẰẲẴẮẶÂẦẨẪẤẬBCDĐEÈẺẼÉẸÊỀỂỄẾỆGHIÌỈĨÍỊKLMNOÒỎÕÓỌÔỒỔỖỐỘƠỜỞỠỚỢPQRSTUÙỦŨÚỤƯỪỬỮỨỰVXYỲỶỸÝỴ"
)

// headingLanguages are the letters each language writes headings with, by hand. served: the help center's own
// serif draws all of them. Else no file of it does, and headings keep the reader's fonts.
var headingLanguages = map[string]struct {
	served  bool
	letters string
}{
	"en":    {true, latinLetters},
	"fr":    {true, latinLetters + "àâæçéèêëîïôœùûüÿÀÂÆÇÉÈÊËÎÏÔŒÙÛÜŸ"},
	"de":    {true, latinLetters + "äöüßÄÖÜẞ"},
	"es":    {true, latinLetters + "áéíñóúü¿¡ªºÁÉÍÑÓÚÜ"},
	"it":    {true, latinLetters + "àèéìíîòóùúÀÈÉÌÍÎÒÓÙÚ"},
	"pt":    {true, latinLetters + "ãáàâçéêíõóôúüªºÃÁÀÂÇÉÊÍÕÓÔÚÜ"},
	"pt-br": {true, latinLetters + "ãáàâçéêíõóôúüªºÃÁÀÂÇÉÊÍÕÓÔÚÜ"},
	"nl":    {true, latinLetters + "áéëèïíóöúüĳÁÉËÈÏÍÓÖÚÜĲ"},
	"vi":    {true, latinLetters + vietnameseLetters + "₫"},
	"pl":    {true, latinLetters + "ąćęłńóśźżĄĆĘŁŃÓŚŹŻ"},
	"sv":    {true, latinLetters + "åäöéÅÄÖÉ"},
	"ru":    {true, latinLetters + russianLetters + "№₽"},
	"ja":    {false, "あいうえおアイウエオ日本語検索記事。、「」"},
	"zh-cn": {false, "简体中文搜索文章帮助中心。，：“”"},
	"ko":    {false, "가나다라한국어도움말문서검색"},

	// Languages the help center names in its menu without words of its own.
	"da": {true, latinLetters + "æøåÆØÅ"},
	"fi": {true, latinLetters + "åäöšžÅÄÖŠŽ"},
	"nb": {true, latinLetters + "æøåòéÆØÅÒÉ"},
	"tr": {true, latinLetters + "çğıöşüâîûÇĞİÖŞÜÂÎÛ"},
	"cs": {true, latinLetters + "áčďéěíňóřšťúůýžÁČĎÉĚÍŇÓŘŠŤÚŮÝŽ"},
	"uk": {true, latinLetters + ukrainianUnique + "№₴ʼ"},
	"id": {true, latinLetters},
	"hu": {true, latinLetters + "áéíóöőúüűÁÉÍÓÖŐÚÜŰ"},
	"ro": {true, latinLetters + "ăâîșțşţĂÂÎȘȚŞŢ"},
	"th": {false, "กขคงจภาษาไทยค้นหา"}, "ar": {false, "ابتثجحخدذرزسشعربية"}, "he": {false, "אבגדהוזחטעברית"},
	"hi": {false, "अआइईकखगहिन्दी"}, "el": {false, "αβγδεζηθάέήίΑΒΓΔ"}, "zh-tw": {false, "繁體中文搜尋文章"},
}

// face is one @font-face of site.css: the characters it says it holds, and those its file draws.
type face struct {
	name, weight string
	ranges       [][2]rune
	draws        map[rune]bool
}

func (f face) names(r rune) bool {
	for _, span := range f.ranges {
		if r >= span[0] && r <= span[1] {
			return true
		}
	}
	return false
}

var (
	facePattern  = regexp.MustCompile(`(?s)@font-face \{(.*?)\}`)
	fileOf       = regexp.MustCompile(`url\("([^"]+)"\)`)
	weightOf     = regexp.MustCompile(`font-weight: (\d+)`)
	rangeOf      = regexp.MustCompile(`unicode-range: ([^;]+);`)
	servedRule   = regexp.MustCompile(`(?s)([^{}]*)\{\s*--served-serif: "Noto Serif",;\s*\}`)
	langSelector = regexp.MustCompile(`:root:lang\(([a-z-]+)\)`)
)

func servedFaces(t *testing.T, built pages) []face {
	t.Helper()
	var faces []face
	for _, block := range facePattern.FindAllStringSubmatch(string(built.style), -1) {
		file, weight, ranges := fileOf.FindStringSubmatch(block[1]), weightOf.FindStringSubmatch(block[1]), rangeOf.FindStringSubmatch(block[1])
		if file == nil || weight == nil {
			t.Fatalf("font face without a file or a weight: %s", block[1])
		}
		draws, err := woff2Runes(built.fonts[file[1]])
		if err != nil {
			t.Fatalf("%s: %v", file[1], err)
		}
		f := face{name: file[1], weight: weight[1], draws: draws}
		if ranges == nil {
			f.ranges = [][2]rune{{0, 0x10ffff}}
		} else {
			for _, item := range strings.Split(ranges[1], ",") {
				from, to, more := strings.Cut(strings.TrimPrefix(strings.TrimSpace(item), "U+"), "-")
				if !more {
					to = from
				}
				first, err1 := strconv.ParseInt(from, 16, 32)
				last, err2 := strconv.ParseInt(to, 16, 32)
				if err1 != nil || err2 != nil {
					t.Fatalf("%s: unicode-range %q", file[1], item)
				}
				f.ranges = append(f.ranges, [2]rune{rune(first), rune(last)})
			}
		}
		faces = append(faces, f)
	}
	return faces
}

// drawnBy is the file a browser takes r from: of the faces that name it, the last one of the sheet.
func drawnBy(faces []face, weight string, r rune) string {
	for i := len(faces) - 1; i >= 0; i-- {
		if faces[i].weight == weight && faces[i].names(r) {
			if faces[i].draws[r] {
				return faces[i].name
			}
			return ""
		}
	}
	return ""
}

// A heading is drawn in one typeface: where the served serif is used, it has every letter, digit and sign of
// the language, in both weights. A script it lacks keeps the reader's own fonts. A reader of a language
// written in Latin letters never downloads the Cyrillic files.
func TestHeadingsUseOneTypefaceInEveryLanguage(t *testing.T) {
	for language := range uiTexts {
		if _, ok := headingLanguages[language]; !ok {
			t.Errorf("no letters listed for %s, a language with words of its own", language)
		}
	}
	for language := range languageNames {
		if _, ok := headingLanguages[language]; !ok {
			t.Errorf("no letters listed for %s, a language of the menu", language)
		}
	}
	built := parsePages()
	faces := servedFaces(t, built)
	served := map[string]bool{}
	if rule := servedRule.FindStringSubmatch(string(built.style)); rule != nil {
		for _, language := range langSelector.FindAllStringSubmatch(rule[1], -1) {
			served[language[1]] = true
		}
	}
	for language, c := range headingLanguages {
		t.Run(language, func(t *testing.T) {
			base, _, _ := strings.Cut(language, "-")
			if served[base] != c.served {
				t.Errorf("served serif = %v, want %v", served[base], c.served)
			}
			for _, weight := range []string{"400", "600"} {
				latin := drawnBy(faces, weight, 'a')
				var missing, foreign []string
				for _, r := range c.letters {
					file := drawnBy(faces, weight, r)
					if file == "" {
						missing = append(missing, string(r))
					} else if file != latin && !strings.ContainsRune(russianLetters+ukrainianUnique+"№₽₴", r) {
						foreign = append(foreign, string(r))
					}
				}
				if c.served && len(missing) > 0 {
					t.Errorf("weight %s draws no %s", weight, strings.Join(missing, " "))
				}
				if !c.served && len(missing) == 0 {
					t.Errorf("weight %s draws every letter, but the language keeps the reader's fonts", weight)
				}
				if len(foreign) > 0 {
					t.Errorf("weight %s loads a second file for %s", weight, strings.Join(foreign, " "))
				}
				for _, r := range headingSigns {
					if file := drawnBy(faces, weight, r); file == "" || file != latin {
						t.Errorf("weight %s draws %q from %q, want the Latin file", weight, r, file)
					}
				}
			}
		})
	}
}

// Where the served serif is not used, the stacks are the reader's own fonts, as they were before it.
func TestSerifStacksWithoutTheServedFontAreTheReadersOwn(t *testing.T) {
	sheet := string(parsePages().style)
	for _, want := range []string{
		"--served-serif: ;",
		`--serif: var(--served-serif) "Iowan Old Style", "Charter", "Bitstream Charter", "Sitka Text", Cambria, "Palatino Linotype", Georgia, serif;`,
	} {
		if !strings.Contains(sheet, want) {
			t.Errorf("site.css lacks %q", want)
		}
	}
	for font, want := range map[string]string{
		"classic-serif":      `var(--served-serif) "Iowan Old Style", "Charter", "Bitstream Charter", "Sitka Text", Cambria, "Palatino Linotype", Georgia, serif`,
		"transitional-serif": `var(--served-serif) Charter, "Bitstream Charter", "Sitka Text", Cambria, serif`,
	} {
		if got := domain.ThemeFontStacks[font]; got != want {
			t.Errorf("%s = %s, want %s", font, got, want)
		}
	}
}
