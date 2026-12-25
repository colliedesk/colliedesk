package helpcenter

// suggestText is the words of the search box's list in one language: what a screen reader hears when
// the list opens. One and N are formats of the count; a language without a set uses its language's or
// English (textKey).
type suggestText struct {
	One, N, None string
}

var suggestTexts = map[string]suggestText{
	"en":    {One: "1 result is available", N: "%d results are available", None: "No suggestions"},
	"fr":    {One: "1 résultat disponible", N: "%d résultats disponibles", None: "Aucune suggestion"},
	"de":    {One: "1 Ergebnis verfügbar", N: "%d Ergebnisse verfügbar", None: "Keine Vorschläge"},
	"es":    {One: "1 resultado disponible", N: "%d resultados disponibles", None: "Sin sugerencias"},
	"it":    {One: "1 risultato disponibile", N: "%d risultati disponibili", None: "Nessun suggerimento"},
	"pt":    {One: "1 resultado disponível", N: "%d resultados disponíveis", None: "Sem sugestões"},
	"pt-br": {One: "1 resultado disponível", N: "%d resultados disponíveis", None: "Nenhuma sugestão"},
	"nl":    {One: "1 resultaat beschikbaar", N: "%d resultaten beschikbaar", None: "Geen suggesties"},
	"ja":    {One: "候補が 1 件あります", N: "候補が %d 件あります", None: "候補はありません"},
	"zh-cn": {One: "有 1 条结果可用", N: "有 %d 条结果可用", None: "没有建议"},
	"ko":    {One: "결과 1개를 볼 수 있습니다", N: "결과 %d개를 볼 수 있습니다", None: "제안이 없습니다"},
	"vi":    {One: "Có 1 kết quả", N: "Có %d kết quả", None: "Không có gợi ý"},
	"pl":    {One: "Dostępny 1 wynik", N: "Dostępne wyniki: %d", None: "Brak podpowiedzi"},
	"sv":    {One: "1 träff tillgänglig", N: "%d träffar tillgängliga", None: "Inga förslag"},
	"ru":    {One: "Доступен 1 результат", N: "Доступно результатов: %d", None: "Нет подсказок"},
}

func suggestTextFor(locale string) suggestText {
	if text, ok := suggestTexts[textKey(locale)]; ok {
		return text
	}
	return suggestTexts["en"]
}
