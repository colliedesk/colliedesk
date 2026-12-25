package helpcenter

// signedInText is what the pages say about articles kept for signed-in customers (#343), in the help
// center's language: the sign-in box of a missing page, for a visitor who did not sign in while the help
// center takes requests, its Check your inbox, and the mark of what only a signed-in visitor sees. The
// box's email label, errors and button are the request pages' (requestText).
type signedInText struct {
	// Title and Text head the sign-in box of a missing page.
	Title, Text string
	// Opens is Check your inbox's line after a link asked from that box; Wrong holds the link (%s) Again
	// back to the box.
	Opens, Wrong, Again string
	// Badge marks what only signed-in customers see; Only says, on the article, that its address opens
	// for no one else.
	Badge, Only string
}

var signedInTexts = map[string]signedInText{
	"en": {Title: "Is this page for signed-in customers?", Text: "Sign in with the address you wrote to us from. We email you a link that opens this page.",
		Opens: "The link opens the page you were looking for.", Wrong: "Wrong address? %s.", Again: "Enter it again",
		Badge: "Signed-in customers", Only: "Only customers who sign in can open this page."},
	"fr": {Title: "Cette page est-elle réservée aux clients connectés ?", Text: "Connectez-vous avec l’adresse depuis laquelle vous nous avez écrit. Nous vous envoyons un lien qui ouvre cette page.",
		Opens: "Le lien ouvre la page que vous cherchiez.", Wrong: "Mauvaise adresse ? %s.", Again: "Saisissez-la de nouveau",
		Badge: "Clients connectés", Only: "Seuls les clients connectés peuvent ouvrir cette page."},
	"de": {Title: "Ist diese Seite für angemeldete Kunden?", Text: "Melden Sie sich mit der Adresse an, von der Sie uns geschrieben haben. Wir senden Ihnen einen Link, der diese Seite öffnet.",
		Opens: "Der Link öffnet die Seite, die Sie gesucht haben.", Wrong: "Falsche Adresse? %s.", Again: "Erneut eingeben",
		Badge: "Angemeldete Kunden", Only: "Nur angemeldete Kunden können diese Seite öffnen."},
	"es": {Title: "¿Esta página es para clientes que iniciaron sesión?", Text: "Inicia sesión con la dirección desde la que nos escribiste. Te enviamos un enlace que abre esta página.",
		Opens: "El enlace abre la página que buscabas.", Wrong: "¿Dirección incorrecta? %s.", Again: "Escríbela de nuevo",
		Badge: "Clientes con sesión iniciada", Only: "Solo los clientes que inician sesión pueden abrir esta página."},
	"it": {Title: "Questa pagina è per i clienti che hanno effettuato l’accesso?", Text: "Accedi con l’indirizzo da cui ci hai scritto. Ti inviamo un link che apre questa pagina.",
		Opens: "Il link apre la pagina che cercavi.", Wrong: "Indirizzo sbagliato? %s.", Again: "Inseriscilo di nuovo",
		Badge: "Clienti che hanno effettuato l’accesso", Only: "Solo i clienti che accedono possono aprire questa pagina."},
	"pt": {Title: "Esta página é para clientes com sessão iniciada?", Text: "Inicie sessão com o endereço a partir do qual nos escreveu. Enviamos-lhe um link que abre esta página.",
		Opens: "O link abre a página que procurava.", Wrong: "Endereço errado? %s.", Again: "Introduza-o de novo",
		Badge: "Clientes com sessão iniciada", Only: "Só os clientes que iniciam sessão podem abrir esta página."},
	"pt-br": {Title: "Esta página é para clientes conectados?", Text: "Entre com o endereço de onde você nos escreveu. Enviamos um link que abre esta página.",
		Opens: "O link abre a página que você procurava.", Wrong: "Endereço errado? %s.", Again: "Digite de novo",
		Badge: "Clientes conectados", Only: "Só clientes que entram podem abrir esta página."},
	"nl": {Title: "Is deze pagina voor ingelogde klanten?", Text: "Log in met het adres waarvandaan u ons schreef. We mailen u een link die deze pagina opent.",
		Opens: "De link opent de pagina die u zocht.", Wrong: "Verkeerd adres? %s.", Again: "Voer het opnieuw in",
		Badge: "Ingelogde klanten", Only: "Alleen klanten die inloggen kunnen deze pagina openen."},
	"ja": {Title: "このページはサインインしたお客様向けですか？", Text: "お問い合わせに使ったメールアドレスでサインインしてください。このページを開くリンクをメールでお送りします。",
		Opens: "リンクから、お探しのページが開きます。", Wrong: "アドレスが違いますか？%s。", Again: "もう一度入力",
		Badge: "サインインしたお客様", Only: "このページはサインインしたお客様だけが開けます。"},
	"zh-cn": {Title: "此页面仅限已登录的客户吗？", Text: "请使用您给我们写信时的邮箱登录。我们会发送一个打开此页面的链接。",
		Opens: "该链接会打开您要找的页面。", Wrong: "地址不对？%s。", Again: "重新输入",
		Badge: "已登录的客户", Only: "只有登录的客户才能打开此页面。"},
	"ko": {Title: "로그인한 고객을 위한 페이지인가요?", Text: "문의하실 때 사용한 주소로 로그인하세요. 이 페이지를 여는 링크를 이메일로 보내 드립니다.",
		Opens: "링크를 누르면 찾으시던 페이지가 열립니다.", Wrong: "주소가 틀렸나요? %s.", Again: "다시 입력",
		Badge: "로그인한 고객", Only: "로그인한 고객만 이 페이지를 열 수 있습니다."},
	"vi": {Title: "Trang này dành cho khách hàng đã đăng nhập?", Text: "Hãy đăng nhập bằng địa chỉ bạn đã dùng để viết cho chúng tôi. Chúng tôi gửi bạn một liên kết mở trang này.",
		Opens: "Liên kết sẽ mở trang bạn đang tìm.", Wrong: "Sai địa chỉ? %s.", Again: "Nhập lại",
		Badge: "Khách hàng đã đăng nhập", Only: "Chỉ khách hàng đã đăng nhập mới mở được trang này."},
	"pl": {Title: "Czy ta strona jest dla zalogowanych klientów?", Text: "Zaloguj się adresem, z którego do nas pisałeś. Wyślemy Ci link, który otworzy tę stronę.",
		Opens: "Link otworzy stronę, której szukasz.", Wrong: "Zły adres? %s.", Again: "Wpisz go ponownie",
		Badge: "Zalogowani klienci", Only: "Tylko zalogowani klienci mogą otworzyć tę stronę."},
	"sv": {Title: "Är den här sidan för inloggade kunder?", Text: "Logga in med adressen du skrev till oss från. Vi mejlar dig en länk som öppnar den här sidan.",
		Opens: "Länken öppnar sidan du letade efter.", Wrong: "Fel adress? %s.", Again: "Skriv in den igen",
		Badge: "Inloggade kunder", Only: "Bara kunder som loggar in kan öppna den här sidan."},
	"ru": {Title: "Эта страница для клиентов, которые вошли?", Text: "Войдите с адреса, с которого писали нам. Мы пришлём ссылку, которая откроет эту страницу.",
		Opens: "Ссылка откроет страницу, которую вы искали.", Wrong: "Не тот адрес? %s.", Again: "Введите его снова",
		Badge: "Клиенты, которые вошли", Only: "Открыть эту страницу могут только клиенты, которые вошли."},
}

// signedInTextFor is the words for locale, as the other pages pick theirs (textKey).
func signedInTextFor(locale string) signedInText {
	if text, ok := signedInTexts[textKey(locale)]; ok {
		return text
	}
	return signedInTexts["en"]
}
