package helpcenter

// beforeSendText is what Before you send (the articles a request is shown before it goes) and Glad it helped
// say, in the help center's language, picked as the request pages pick theirs (requestTextFor).
type beforeSendText struct {
	// Before you send: the title, its line and the link down to the request.
	Title, Lede, Skip, ListLabel, NewTab, Answered string
	// Help chat instead of the list: AskBefore, then the link AskLink.
	AskBefore, AskLink string
	// The request waiting under the articles.
	StillTitle, Ready, Send, Edit string
	// From holds the address the request is from.
	From string
	// Glad it helped, after "This answered my question".
	GladTitle, GladText, BackArticle, BackHelpCenter, NeedUs string
}

var beforeSendTexts = map[string]beforeSendText{
	"en": {From: "From %s", Title: "Before you send", Lede: "These articles may answer your question now.", Skip: "Skip to your request", ListLabel: "Suggested articles",
		NewTab: "(opens in a new tab)", Answered: "This answered my question", AskBefore: "Rather ask a question?", AskLink: "Ask our assistant",
		StillTitle: "Still need to write to us?", Ready: "Your request is ready. Nothing is sent until you press Send my request.",
		Send: "Send my request", Edit: "Edit request", GladTitle: "Glad it helped", GladText: "Your request was not sent.",
		BackArticle: "Back to the article", BackHelpCenter: "Back to the help center", NeedUs: "Need us after all?"},
	"fr": {From: "De %s", Title: "Avant d’envoyer", Lede: "Ces articles répondent peut-être déjà à votre question.", Skip: "Aller à votre demande", ListLabel: "Articles suggérés",
		NewTab: "(s’ouvre dans un nouvel onglet)", Answered: "Cela a répondu à ma question", AskBefore: "Vous préférez poser une question ?", AskLink: "Demander à notre assistant",
		StillTitle: "Vous devez encore nous écrire ?", Ready: "Votre demande est prête. Rien n’est envoyé tant que vous n’appuyez pas sur Envoyer ma demande.",
		Send: "Envoyer ma demande", Edit: "Modifier la demande", GladTitle: "Ravi que cela vous ait aidé", GladText: "Votre demande n’a pas été envoyée.",
		BackArticle: "Retour à l’article", BackHelpCenter: "Retour au centre d’aide", NeedUs: "Vous avez finalement besoin de nous ?"},
	"de": {From: "Von %s", Title: "Bevor Sie senden", Lede: "Diese Artikel beantworten Ihre Frage vielleicht schon.", Skip: "Zu Ihrer Anfrage springen", ListLabel: "Vorgeschlagene Artikel",
		NewTab: "(öffnet in einem neuen Tab)", Answered: "Das hat meine Frage beantwortet", AskBefore: "Lieber eine Frage stellen?", AskLink: "Unseren Assistenten fragen",
		StillTitle: "Möchten Sie uns trotzdem schreiben?", Ready: "Ihre Anfrage ist bereit. Nichts wird gesendet, bis Sie auf Anfrage senden drücken.",
		Send: "Anfrage senden", Edit: "Anfrage bearbeiten", GladTitle: "Schön, dass es geholfen hat", GladText: "Ihre Anfrage wurde nicht gesendet.",
		BackArticle: "Zurück zum Artikel", BackHelpCenter: "Zurück zum Hilfe-Center", NeedUs: "Brauchen Sie uns doch?"},
	"es": {From: "De %s", Title: "Antes de enviar", Lede: "Estos artículos quizá ya respondan a tu pregunta.", Skip: "Ir a tu solicitud", ListLabel: "Artículos sugeridos",
		NewTab: "(se abre en una pestaña nueva)", Answered: "Esto respondió a mi pregunta", AskBefore: "¿Prefieres hacer una pregunta?", AskLink: "Preguntar a nuestro asistente",
		StillTitle: "¿Aún necesitas escribirnos?", Ready: "Tu solicitud está lista. No se envía nada hasta que pulses Enviar mi solicitud.",
		Send: "Enviar mi solicitud", Edit: "Editar la solicitud", GladTitle: "Nos alegra que te haya ayudado", GladText: "Tu solicitud no se envió.",
		BackArticle: "Volver al artículo", BackHelpCenter: "Volver al centro de ayuda", NeedUs: "¿Al final nos necesitas?"},
	"it": {From: "Da %s", Title: "Prima di inviare", Lede: "Questi articoli potrebbero già rispondere alla tua domanda.", Skip: "Vai alla tua richiesta", ListLabel: "Articoli suggeriti",
		NewTab: "(si apre in una nuova scheda)", Answered: "Questo ha risposto alla mia domanda", AskBefore: "Preferisci fare una domanda?", AskLink: "Chiedi al nostro assistente",
		StillTitle: "Devi ancora scriverci?", Ready: "La tua richiesta è pronta. Non viene inviato nulla finché non premi Invia la mia richiesta.",
		Send: "Invia la mia richiesta", Edit: "Modifica la richiesta", GladTitle: "Felici di esserti stati utili", GladText: "La tua richiesta non è stata inviata.",
		BackArticle: "Torna all’articolo", BackHelpCenter: "Torna al centro assistenza", NeedUs: "Ti serviamo comunque?"},
	"pt": {From: "De %s", Title: "Antes de enviar", Lede: "Estes artigos talvez já respondam à sua pergunta.", Skip: "Ir para o seu pedido", ListLabel: "Artigos sugeridos",
		NewTab: "(abre num novo separador)", Answered: "Isto respondeu à minha pergunta", AskBefore: "Prefere fazer uma pergunta?", AskLink: "Perguntar ao nosso assistente",
		StillTitle: "Ainda precisa de nos escrever?", Ready: "O seu pedido está pronto. Nada é enviado até premir Enviar o meu pedido.",
		Send: "Enviar o meu pedido", Edit: "Editar o pedido", GladTitle: "Ainda bem que ajudou", GladText: "O seu pedido não foi enviado.",
		BackArticle: "Voltar ao artigo", BackHelpCenter: "Voltar ao centro de ajuda", NeedUs: "Afinal precisa de nós?"},
	"pt-br": {From: "De %s", Title: "Antes de enviar", Lede: "Estes artigos talvez já respondam à sua pergunta.", Skip: "Ir para a sua solicitação", ListLabel: "Artigos sugeridos",
		NewTab: "(abre em uma nova aba)", Answered: "Isso respondeu à minha pergunta", AskBefore: "Prefere fazer uma pergunta?", AskLink: "Perguntar ao nosso assistente",
		StillTitle: "Ainda precisa nos escrever?", Ready: "Sua solicitação está pronta. Nada é enviado até você clicar em Enviar minha solicitação.",
		Send: "Enviar minha solicitação", Edit: "Editar a solicitação", GladTitle: "Que bom que ajudou", GladText: "Sua solicitação não foi enviada.",
		BackArticle: "Voltar ao artigo", BackHelpCenter: "Voltar à central de ajuda", NeedUs: "Precisa da gente afinal?"},
	"nl": {From: "Van %s", Title: "Voordat u verstuurt", Lede: "Deze artikelen beantwoorden uw vraag misschien al.", Skip: "Naar uw aanvraag", ListLabel: "Voorgestelde artikelen",
		NewTab: "(opent in een nieuw tabblad)", Answered: "Dit beantwoordde mijn vraag", AskBefore: "Liever een vraag stellen?", AskLink: "Vraag het onze assistent",
		StillTitle: "Wilt u ons toch schrijven?", Ready: "Uw aanvraag staat klaar. Er wordt niets verstuurd tot u op Mijn aanvraag versturen drukt.",
		Send: "Mijn aanvraag versturen", Edit: "Aanvraag bewerken", GladTitle: "Fijn dat het hielp", GladText: "Uw aanvraag is niet verstuurd.",
		BackArticle: "Terug naar het artikel", BackHelpCenter: "Terug naar het helpcentrum", NeedUs: "Toch hulp nodig?"},
	"ja": {From: "送信元: %s", Title: "送信する前に", Lede: "これらの記事で解決できるかもしれません。", Skip: "リクエストへ移動", ListLabel: "おすすめの記事",
		NewTab: "（新しいタブで開きます）", Answered: "これで解決しました", AskBefore: "質問してみますか？", AskLink: "アシスタントに聞く",
		StillTitle: "それでも問い合わせますか？", Ready: "リクエストの準備ができています。「リクエストを送信」を押すまで何も送信されません。",
		Send: "リクエストを送信", Edit: "リクエストを編集", GladTitle: "お役に立ててよかったです", GladText: "リクエストは送信されていません。",
		BackArticle: "記事に戻る", BackHelpCenter: "ヘルプセンターに戻る", NeedUs: "やはり問い合わせますか？"},
	"zh-cn": {From: "来自 %s", Title: "发送之前", Lede: "这些文章也许已经能解答您的问题。", Skip: "跳到您的请求", ListLabel: "推荐文章",
		NewTab: "（在新标签页中打开）", Answered: "这解答了我的问题", AskBefore: "想直接提问？", AskLink: "询问我们的助手",
		StillTitle: "仍需要联系我们？", Ready: "您的请求已准备好。在您点击“发送我的请求”之前不会发送任何内容。",
		Send: "发送我的请求", Edit: "编辑请求", GladTitle: "很高兴能帮到您", GladText: "您的请求未发送。",
		BackArticle: "返回文章", BackHelpCenter: "返回帮助中心", NeedUs: "仍然需要我们？"},
	"ko": {From: "보낸 사람: %s", Title: "보내기 전에", Lede: "이 문서들이 질문에 대한 답이 될 수 있습니다.", Skip: "요청으로 이동", ListLabel: "추천 문서",
		NewTab: "(새 탭에서 열림)", Answered: "질문이 해결되었습니다", AskBefore: "질문하시겠어요?", AskLink: "어시스턴트에게 묻기",
		StillTitle: "그래도 문의하시겠어요?", Ready: "요청이 준비되었습니다. 요청 보내기를 누르기 전에는 아무것도 보내지 않습니다.",
		Send: "요청 보내기", Edit: "요청 수정", GladTitle: "도움이 되어 기쁩니다", GladText: "요청은 보내지 않았습니다.",
		BackArticle: "문서로 돌아가기", BackHelpCenter: "도움말 센터로 돌아가기", NeedUs: "그래도 도움이 필요하신가요?"},
	"vi": {From: "Từ %s", Title: "Trước khi gửi", Lede: "Những bài viết này có thể đã trả lời câu hỏi của bạn.", Skip: "Đến yêu cầu của bạn", ListLabel: "Bài viết gợi ý",
		NewTab: "(mở trong thẻ mới)", Answered: "Bài này đã trả lời câu hỏi của tôi", AskBefore: "Muốn đặt câu hỏi?", AskLink: "Hỏi trợ lý của chúng tôi",
		StillTitle: "Vẫn cần viết cho chúng tôi?", Ready: "Yêu cầu của bạn đã sẵn sàng. Không có gì được gửi cho đến khi bạn bấm Gửi yêu cầu.",
		Send: "Gửi yêu cầu", Edit: "Sửa yêu cầu", GladTitle: "Rất vui vì đã giúp được bạn", GladText: "Yêu cầu của bạn chưa được gửi.",
		BackArticle: "Quay lại bài viết", BackHelpCenter: "Quay lại trung tâm trợ giúp", NeedUs: "Vẫn cần chúng tôi?"},
	"pl": {From: "Od %s", Title: "Zanim wyślesz", Lede: "Te artykuły mogą już odpowiadać na Twoje pytanie.", Skip: "Przejdź do zgłoszenia", ListLabel: "Proponowane artykuły",
		NewTab: "(otwiera się w nowej karcie)", Answered: "To odpowiedziało na moje pytanie", AskBefore: "Wolisz zadać pytanie?", AskLink: "Zapytaj naszego asystenta",
		StillTitle: "Nadal chcesz do nas napisać?", Ready: "Twoje zgłoszenie jest gotowe. Nic nie zostanie wysłane, dopóki nie naciśniesz Wyślij zgłoszenie.",
		Send: "Wyślij zgłoszenie", Edit: "Edytuj zgłoszenie", GladTitle: "Cieszymy się, że pomogło", GladText: "Twoje zgłoszenie nie zostało wysłane.",
		BackArticle: "Wróć do artykułu", BackHelpCenter: "Wróć do centrum pomocy", NeedUs: "Jednak nas potrzebujesz?"},
	"sv": {From: "Från %s", Title: "Innan du skickar", Lede: "De här artiklarna kanske redan besvarar din fråga.", Skip: "Gå till din förfrågan", ListLabel: "Föreslagna artiklar",
		NewTab: "(öppnas i en ny flik)", Answered: "Det här besvarade min fråga", AskBefore: "Vill du hellre ställa en fråga?", AskLink: "Fråga vår assistent",
		StillTitle: "Behöver du fortfarande skriva till oss?", Ready: "Din förfrågan är klar. Inget skickas förrän du trycker på Skicka min förfrågan.",
		Send: "Skicka min förfrågan", Edit: "Redigera förfrågan", GladTitle: "Kul att det hjälpte", GladText: "Din förfrågan skickades inte.",
		BackArticle: "Tillbaka till artikeln", BackHelpCenter: "Tillbaka till hjälpcentret", NeedUs: "Behöver du oss ändå?"},
	"ru": {From: "От %s", Title: "Перед отправкой", Lede: "Возможно, эти статьи уже отвечают на ваш вопрос.", Skip: "Перейти к запросу", ListLabel: "Подходящие статьи",
		NewTab: "(откроется в новой вкладке)", Answered: "Это ответило на мой вопрос", AskBefore: "Хотите задать вопрос?", AskLink: "Спросить нашего ассистента",
		StillTitle: "Всё ещё нужно написать нам?", Ready: "Ваш запрос готов. Ничего не отправится, пока вы не нажмёте «Отправить запрос».",
		Send: "Отправить запрос", Edit: "Изменить запрос", GladTitle: "Рады, что это помогло", GladText: "Ваш запрос не отправлен.",
		BackArticle: "Вернуться к статье", BackHelpCenter: "Вернуться в центр помощи", NeedUs: "Всё-таки нужна помощь?"},
}

// beforeSendTextFor is Before you send's words for locale, as the request pages pick theirs.
func beforeSendTextFor(locale string) beforeSendText {
	if text, ok := beforeSendTexts[textKey(locale)]; ok {
		return text
	}
	return beforeSendTexts["en"]
}
