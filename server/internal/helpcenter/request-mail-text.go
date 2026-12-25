package helpcenter

import (
	"strings"
	"unicode"
)

// requestMailText is what the emails of the request pages say, in the help center's language. An email
// never repeats what the visitor typed (subject, description, name): whoever typed the address may not
// own it, and the email must not carry their words to someone else. It names the help center's host, so
// the owner knows where the address was entered.
type requestMailText struct {
	// ConfirmSubject and SignInSubject take the help center's title.
	ConfirmSubject, SignInSubject string
	// Confirm and SignIn take the host the address was entered on; the link follows on its own line.
	Confirm, SignIn string
	// NotYou ends every email.
	NotYou string
}

var requestMailTexts = map[string]requestMailText{
	"en": {ConfirmSubject: "Confirm your request to %s", SignInSubject: "Sign in to your requests on %s",
		Confirm: "Someone entered this address on %s to send a request. To send it, open this link within 7 days and press Confirm request:",
		SignIn:  "Someone asked to see the requests of this address on %s. To sign in, open this link within 30 minutes and press Sign in:",
		NotYou:  "If it was not you, ignore this email; nothing happens."},
	"fr": {ConfirmSubject: "Confirmez votre demande à %s", SignInSubject: "Connectez-vous à vos demandes sur %s",
		Confirm: "Quelqu’un a saisi cette adresse sur %s pour envoyer une demande. Pour l’envoyer, ouvrez ce lien dans les 7 jours et appuyez sur Confirmer la demande :",
		SignIn:  "Quelqu’un a demandé à voir les demandes de cette adresse sur %s. Pour vous connecter, ouvrez ce lien dans les 30 minutes et appuyez sur Se connecter :",
		NotYou:  "Si ce n’était pas vous, ignorez cet e-mail ; il ne se passera rien."},
	"de": {ConfirmSubject: "Bestätigen Sie Ihre Anfrage an %s", SignInSubject: "Bei Ihren Anfragen auf %s anmelden",
		Confirm: "Jemand hat diese Adresse auf %s eingegeben, um eine Anfrage zu senden. Um sie zu senden, öffnen Sie diesen Link innerhalb von 7 Tagen und klicken Sie auf Anfrage bestätigen:",
		SignIn:  "Jemand möchte die Anfragen dieser Adresse auf %s sehen. Um sich anzumelden, öffnen Sie diesen Link innerhalb von 30 Minuten und klicken Sie auf Anmelden:",
		NotYou:  "Wenn Sie das nicht waren, ignorieren Sie diese E-Mail; es passiert nichts."},
	"es": {ConfirmSubject: "Confirma tu solicitud a %s", SignInSubject: "Inicia sesión en tus solicitudes de %s",
		Confirm: "Alguien escribió esta dirección en %s para enviar una solicitud. Para enviarla, abre este enlace en los próximos 7 días y pulsa Confirmar solicitud:",
		SignIn:  "Alguien pidió ver las solicitudes de esta dirección en %s. Para iniciar sesión, abre este enlace en los próximos 30 minutos y pulsa Iniciar sesión:",
		NotYou:  "Si no fuiste tú, ignora este correo; no pasará nada."},
	"it": {ConfirmSubject: "Conferma la tua richiesta a %s", SignInSubject: "Accedi alle tue richieste su %s",
		Confirm: "Qualcuno ha inserito questo indirizzo su %s per inviare una richiesta. Per inviarla, apri questo link entro 7 giorni e premi Conferma richiesta:",
		SignIn:  "Qualcuno ha chiesto di vedere le richieste di questo indirizzo su %s. Per accedere, apri questo link entro 30 minuti e premi Accedi:",
		NotYou:  "Se non sei stato tu, ignora questa email; non succede nulla."},
	"pt": {ConfirmSubject: "Confirme o seu pedido a %s", SignInSubject: "Entre nos seus pedidos em %s",
		Confirm: "Alguém introduziu este endereço em %s para enviar um pedido. Para o enviar, abra esta ligação no prazo de 7 dias e prima Confirmar pedido:",
		SignIn:  "Alguém pediu para ver os pedidos deste endereço em %s. Para entrar, abra esta ligação no prazo de 30 minutos e prima Entrar:",
		NotYou:  "Se não foi você, ignore este email; nada acontece."},
	"pt-br": {ConfirmSubject: "Confirme sua solicitação para %s", SignInSubject: "Entre nas suas solicitações em %s",
		Confirm: "Alguém digitou este endereço em %s para enviar uma solicitação. Para enviá-la, abra este link em até 7 dias e clique em Confirmar solicitação:",
		SignIn:  "Alguém pediu para ver as solicitações deste endereço em %s. Para entrar, abra este link em até 30 minutos e clique em Entrar:",
		NotYou:  "Se não foi você, ignore este e-mail; nada acontece."},
	"nl": {ConfirmSubject: "Bevestig uw verzoek aan %s", SignInSubject: "Aanmelden bij uw verzoeken op %s",
		Confirm: "Iemand heeft dit adres op %s ingevuld om een verzoek te sturen. Open deze link binnen 7 dagen en klik op Verzoek bevestigen om het te sturen:",
		SignIn:  "Iemand wil de verzoeken van dit adres op %s bekijken. Open deze link binnen 30 minuten en klik op Aanmelden om u aan te melden:",
		NotYou:  "Was u dit niet, negeer deze e-mail dan; er gebeurt niets."},
	"ja": {ConfirmSubject: "%s へのお問い合わせを確認してください", SignInSubject: "%s のお問い合わせ履歴にサインイン",
		Confirm: "%s でこのメールアドレスを使ってお問い合わせが入力されました。送信するには、7 日以内にこのリンクを開いて「お問い合わせを確認」を押してください。",
		SignIn:  "%s でこのメールアドレスのお問い合わせ履歴の表示が求められました。サインインするには、30 分以内にこのリンクを開いて「サインイン」を押してください。",
		NotYou:  "お心当たりがない場合は、このメールを無視してください。何も起こりません。"},
	"zh-cn": {ConfirmSubject: "确认您提交给 %s 的请求", SignInSubject: "登录 %s 上的我的请求",
		Confirm: "有人在 %s 上填写了此邮箱地址以提交请求。如需提交，请在 7 天内打开此链接并点击“确认请求”：",
		SignIn:  "有人请求查看此邮箱地址在 %s 上的请求。如需登录，请在 30 分钟内打开此链接并点击“登录”：",
		NotYou:  "如果不是您本人操作，请忽略此邮件，不会有任何影响。"},
	"ko": {ConfirmSubject: "%s에 보낸 요청을 확인하세요", SignInSubject: "%s의 내 요청에 로그인",
		Confirm: "누군가 %s에서 요청을 보내려고 이 주소를 입력했습니다. 보내려면 7일 안에 이 링크를 열고 요청 확인을 누르세요:",
		SignIn:  "누군가 %s에서 이 주소의 요청을 보려고 했습니다. 로그인하려면 30분 안에 이 링크를 열고 로그인을 누르세요:",
		NotYou:  "본인이 아니라면 이 이메일을 무시하세요. 아무 일도 일어나지 않습니다."},
	"vi": {ConfirmSubject: "Xác nhận yêu cầu bạn gửi tới %s", SignInSubject: "Đăng nhập để xem yêu cầu của bạn trên %s",
		Confirm: "Ai đó đã nhập địa chỉ này trên %s để gửi một yêu cầu. Để gửi, hãy mở liên kết này trong vòng 7 ngày và bấm Xác nhận yêu cầu:",
		SignIn:  "Ai đó đã muốn xem các yêu cầu của địa chỉ này trên %s. Để đăng nhập, hãy mở liên kết này trong vòng 30 phút và bấm Đăng nhập:",
		NotYou:  "Nếu không phải bạn, hãy bỏ qua email này; sẽ không có gì xảy ra."},
	"pl": {ConfirmSubject: "Potwierdź swoje zgłoszenie do %s", SignInSubject: "Zaloguj się do swoich zgłoszeń w %s",
		Confirm: "Ktoś wpisał ten adres w %s, aby wysłać zgłoszenie. Aby je wysłać, otwórz ten link w ciągu 7 dni i kliknij Potwierdź zgłoszenie:",
		SignIn:  "Ktoś chciał zobaczyć zgłoszenia tego adresu w %s. Aby się zalogować, otwórz ten link w ciągu 30 minut i kliknij Zaloguj się:",
		NotYou:  "Jeśli to nie Ty, zignoruj tę wiadomość; nic się nie stanie."},
	"sv": {ConfirmSubject: "Bekräfta ditt ärende till %s", SignInSubject: "Logga in på dina ärenden hos %s",
		Confirm: "Någon har angett den här adressen på %s för att skicka ett ärende. Öppna länken inom 7 dagar och tryck på Bekräfta ärendet för att skicka det:",
		SignIn:  "Någon vill se den här adressens ärenden på %s. Öppna länken inom 30 minuter och tryck på Logga in för att logga in:",
		NotYou:  "Om det inte var du kan du strunta i det här mejlet; ingenting händer."},
	"ru": {ConfirmSubject: "Подтвердите обращение в %s", SignInSubject: "Вход в ваши обращения на %s",
		Confirm: "Кто-то указал этот адрес на %s, чтобы отправить обращение. Чтобы отправить его, откройте эту ссылку в течение 7 дней и нажмите «Подтвердить обращение»:",
		SignIn:  "Кто-то хочет посмотреть обращения с этого адреса на %s. Чтобы войти, откройте эту ссылку в течение 30 минут и нажмите «Войти»:",
		NotYou:  "Если это были не вы, просто проигнорируйте это письмо: ничего не произойдёт."},
}

// requestMailTextFor is the emails' words for locale, as the pages pick theirs (textKey).
func requestMailTextFor(locale string) requestMailText {
	if text, ok := requestMailTexts[textKey(locale)]; ok {
		return text
	}
	return requestMailTexts["en"]
}

// MaxRequestMailTitle bounds the help center's title in an email's sender name and subject.
const MaxRequestMailTitle = 60

// RequestMailTitle is a help center's title as an email shows it: control characters and line breaks
// out, spaces folded, at most MaxRequestMailTitle characters.
func RequestMailTitle(title string) string {
	cleaned := strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, title)), " ")
	if runes := []rune(cleaned); len(runes) > MaxRequestMailTitle {
		cleaned = strings.TrimSpace(string(runes[:MaxRequestMailTitle]))
	}
	return cleaned
}

// RequestMail is the subject and body of a request page's email: a request's confirmation (confirm) or
// a sign-in link of My requests, in locale, for the help center titled title on host, with link on its
// own line.
func RequestMail(locale string, confirm bool, title, host, link string) (subject, body string) {
	text := requestMailTextFor(locale)
	title = RequestMailTitle(title)
	if title == "" {
		title = host
	}
	subjectFormat, lead := text.SignInSubject, text.SignIn
	if confirm {
		subjectFormat, lead = text.ConfirmSubject, text.Confirm
	}
	return strings.Replace(subjectFormat, "%s", title, 1), strings.Replace(lead, "%s", host, 1) + "\n\n" + link + "\n\n" + text.NotYou + "\n"
}
