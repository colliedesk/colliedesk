package autoanswer

import "strings"

// Text is what the customer reads about a reply AI sent by itself (#281 Q14): the lines under the reply
// in the email, and the page behind its two links (/f/<token>). The help center's 15 languages, in the
// register of its other words (formal Sie in de, vous in fr, polite in ja and ko). %s is the team's name,
// or the subject in About.
type Text struct {
	// The email's footer: who wrote it, the question, the two link labels and the third way.
	Written, Question, HelpedLink, DidntLink, ReplyAnyway string
	// ReachPerson is the way to a person when the email carries no links.
	ReachPerson string
	// The page: the question and its buttons, the thanks, the hand-off, and a link that no longer works.
	AskTitle, About, Yes, No           string
	ThanksTitle, ThanksBody, StillNeed string
	PersonTitle, Passed, Already       string
	ExpiredTitle, ExpiredBody          string
}

var texts = map[string]Text{
	"en": {
		ReachPerson: "Reply to this email and a person will answer.",
		Written:     "This reply was written by AI from %s’s help articles.", Question: "Did it answer your question?",
		HelpedLink: "Yes, it helped:", DidntLink: "No, I need a person:", ReplyAnyway: "Or just reply to this email.",
		AskTitle: "Did our answer help?", About: "About your message “%s”.", Yes: "Yes, it helped", No: "No, I need a person",
		ThanksTitle: "Thanks for letting us know", ThanksBody: "We are glad it helped. Reply to the email any time if you need more.",
		StillNeed: "Actually, I still need a person", PersonTitle: "A person will reply",
		Passed: "We passed your question to %s. They will answer by email.", Already: "You already asked for a person. %s will answer by email.",
		ExpiredTitle: "This link no longer works", ExpiredBody: "Reply to the email you received and a person will read it.",
	},
	"fr": {
		ReachPerson: "Répondez à cet e-mail et une personne vous répondra.",
		Written:     "Cette réponse a été rédigée par une IA à partir des articles d’aide de %s.", Question: "Avez-vous obtenu la réponse à votre question ?",
		HelpedLink: "Oui, cela m’a aidé :", DidntLink: "Non, je souhaite parler à une personne :", ReplyAnyway: "Vous pouvez aussi simplement répondre à cet e-mail.",
		AskTitle: "Notre réponse vous a-t-elle aidé ?", About: "À propos de votre message « %s ».", Yes: "Oui, cela m’a aidé", No: "Non, je veux une personne",
		ThanksTitle: "Merci de nous l’avoir indiqué", ThanksBody: "Nous sommes ravis d’avoir pu vous aider. Répondez à l’e-mail si vous avez besoin d’autre chose.",
		StillNeed: "Je veux finalement une personne", PersonTitle: "Une personne va vous répondre",
		Passed: "Nous avons transmis votre question à %s. Vous recevrez une réponse par e-mail.", Already: "Vous avez déjà demandé une personne. %s vous répondra par e-mail.",
		ExpiredTitle: "Ce lien ne fonctionne plus", ExpiredBody: "Répondez à l’e-mail que vous avez reçu et une personne le lira.",
	},
	"de": {
		ReachPerson: "Antworten Sie auf diese E-Mail, und eine Person antwortet Ihnen.",
		Written:     "Diese Antwort hat eine KI aus den Hilfeartikeln von %s geschrieben.", Question: "Hat sie Ihre Frage beantwortet?",
		HelpedLink: "Ja, das hat geholfen:", DidntLink: "Nein, ich brauche eine Person:", ReplyAnyway: "Oder antworten Sie einfach auf diese E-Mail.",
		AskTitle: "Hat unsere Antwort geholfen?", About: "Zu Ihrer Nachricht „%s“.", Yes: "Ja, das hat geholfen", No: "Nein, ich brauche eine Person",
		ThanksTitle: "Danke für Ihre Rückmeldung", ThanksBody: "Schön, dass es geholfen hat. Antworten Sie jederzeit auf die E-Mail, wenn Sie mehr brauchen.",
		StillNeed: "Ich brauche doch eine Person", PersonTitle: "Eine Person antwortet Ihnen",
		Passed: "Wir haben Ihre Frage an %s weitergegeben. Sie erhalten die Antwort per E-Mail.", Already: "Sie haben bereits eine Person angefragt. %s antwortet Ihnen per E-Mail.",
		ExpiredTitle: "Dieser Link funktioniert nicht mehr", ExpiredBody: "Antworten Sie auf die E-Mail, die Sie erhalten haben, und eine Person liest sie.",
	},
	"es": {
		ReachPerson: "Responde a este correo y te contestará una persona.",
		Written:     "Esta respuesta la escribió una IA a partir de los artículos de ayuda de %s.", Question: "¿Ha respondido a tu pregunta?",
		HelpedLink: "Sí, me ha ayudado:", DidntLink: "No, necesito una persona:", ReplyAnyway: "O simplemente responde a este correo.",
		AskTitle: "¿Te ha ayudado nuestra respuesta?", About: "Sobre tu mensaje «%s».", Yes: "Sí, me ha ayudado", No: "No, necesito una persona",
		ThanksTitle: "Gracias por decírnoslo", ThanksBody: "Nos alegra que te haya ayudado. Responde al correo cuando necesites algo más.",
		StillNeed: "En realidad necesito una persona", PersonTitle: "Una persona te responderá",
		Passed: "Hemos pasado tu pregunta a %s. Te responderán por correo.", Already: "Ya pediste hablar con una persona. %s te responderá por correo.",
		ExpiredTitle: "Este enlace ya no funciona", ExpiredBody: "Responde al correo que recibiste y una persona lo leerá.",
	},
	"it": {
		ReachPerson: "Rispondi a questa email e ti risponderà una persona.",
		Written:     "Questa risposta è stata scritta da un’IA in base agli articoli di aiuto di %s.", Question: "Ha risposto alla tua domanda?",
		HelpedLink: "Sì, mi è stata utile:", DidntLink: "No, mi serve una persona:", ReplyAnyway: "Oppure rispondi semplicemente a questa email.",
		AskTitle: "La nostra risposta ti è stata utile?", About: "Riguardo al tuo messaggio «%s».", Yes: "Sì, mi è stata utile", No: "No, mi serve una persona",
		ThanksTitle: "Grazie per avercelo detto", ThanksBody: "Siamo contenti che ti sia stata utile. Rispondi all’email quando vuoi se ti serve altro.",
		StillNeed: "In realtà mi serve una persona", PersonTitle: "Ti risponderà una persona",
		Passed: "Abbiamo passato la tua domanda a %s. Ti risponderanno via email.", Already: "Hai già chiesto una persona. %s ti risponderà via email.",
		ExpiredTitle: "Questo link non funziona più", ExpiredBody: "Rispondi all’email che hai ricevuto e una persona la leggerà.",
	},
	"pt": {
		ReachPerson: "Responda a este email e uma pessoa vai responder.",
		Written:     "Esta resposta foi escrita por IA a partir dos artigos de ajuda de %s.", Question: "Respondeu à sua pergunta?",
		HelpedLink: "Sim, ajudou:", DidntLink: "Não, preciso de uma pessoa:", ReplyAnyway: "Ou responda simplesmente a este email.",
		AskTitle: "A nossa resposta ajudou?", About: "Sobre a sua mensagem «%s».", Yes: "Sim, ajudou", No: "Não, preciso de uma pessoa",
		ThanksTitle: "Obrigado por nos dizer", ThanksBody: "Ainda bem que ajudou. Responda ao email quando precisar de mais alguma coisa.",
		StillNeed: "Afinal preciso de uma pessoa", PersonTitle: "Uma pessoa vai responder",
		Passed: "Passámos a sua pergunta a %s. Vai receber a resposta por email.", Already: "Já pediu uma pessoa. %s vai responder por email.",
		ExpiredTitle: "Esta ligação já não funciona", ExpiredBody: "Responda ao email que recebeu e uma pessoa vai lê-lo.",
	},
	"pt-br": {
		ReachPerson: "Responda a este e-mail e uma pessoa vai responder.",
		Written:     "Esta resposta foi escrita por IA a partir dos artigos de ajuda de %s.", Question: "Ela respondeu à sua pergunta?",
		HelpedLink: "Sim, ajudou:", DidntLink: "Não, preciso de uma pessoa:", ReplyAnyway: "Ou apenas responda a este e-mail.",
		AskTitle: "Nossa resposta ajudou?", About: "Sobre sua mensagem “%s”.", Yes: "Sim, ajudou", No: "Não, preciso de uma pessoa",
		ThanksTitle: "Obrigado por nos contar", ThanksBody: "Que bom que ajudou. Responda ao e-mail quando precisar de mais alguma coisa.",
		StillNeed: "Ainda preciso de uma pessoa", PersonTitle: "Uma pessoa vai responder",
		Passed: "Passamos sua pergunta para %s. Você vai receber a resposta por e-mail.", Already: "Você já pediu uma pessoa. %s vai responder por e-mail.",
		ExpiredTitle: "Este link não funciona mais", ExpiredBody: "Responda ao e-mail que você recebeu e uma pessoa vai lê-lo.",
	},
	"nl": {
		ReachPerson: "Beantwoord deze e-mail en een persoon antwoordt u.",
		Written:     "Dit antwoord is door AI geschreven op basis van de helpartikelen van %s.", Question: "Heeft het uw vraag beantwoord?",
		HelpedLink: "Ja, het hielp:", DidntLink: "Nee, ik wil een persoon:", ReplyAnyway: "Of beantwoord deze e-mail gewoon.",
		AskTitle: "Heeft ons antwoord geholpen?", About: "Over uw bericht ‘%s’.", Yes: "Ja, het hielp", No: "Nee, ik wil een persoon",
		ThanksTitle: "Bedankt voor uw reactie", ThanksBody: "Fijn dat het hielp. Beantwoord de e-mail als u nog iets nodig hebt.",
		StillNeed: "Ik wil toch een persoon", PersonTitle: "Een persoon antwoordt u",
		Passed: "We hebben uw vraag doorgegeven aan %s. U krijgt antwoord per e-mail.", Already: "U hebt al om een persoon gevraagd. %s antwoordt u per e-mail.",
		ExpiredTitle: "Deze link werkt niet meer", ExpiredBody: "Beantwoord de e-mail die u hebt ontvangen en een persoon leest hem.",
	},
	"ja": {
		ReachPerson: "このメールにご返信いただければ、担当者がお答えします。",
		Written:     "この返信は %s のヘルプ記事をもとに AI が作成しました。", Question: "ご質問への回答になりましたか?",
		HelpedLink: "はい、役に立ちました:", DidntLink: "いいえ、担当者と話したい:", ReplyAnyway: "このメールに直接ご返信いただくこともできます。",
		AskTitle: "回答はお役に立ちましたか?", About: "「%s」についてのお問い合わせです。", Yes: "はい、役に立ちました", No: "いいえ、担当者と話したい",
		ThanksTitle: "お知らせいただきありがとうございます", ThanksBody: "お役に立てて何よりです。ほかにご用件があれば、いつでもメールにご返信ください。",
		StillNeed: "やはり担当者と話したい", PersonTitle: "担当者が返信します",
		Passed: "ご質問を %s にお伝えしました。メールでご回答いたします。", Already: "すでに担当者への対応をご依頼いただいています。%s からメールでご回答いたします。",
		ExpiredTitle: "このリンクは無効になりました", ExpiredBody: "受け取ったメールにご返信いただければ、担当者が拝見します。",
	},
	"zh-cn": {
		ReachPerson: "回复这封邮件，会有人工为您解答。",
		Written:     "此回复由 AI 根据 %s 的帮助文章撰写。", Question: "它解答了您的问题吗？",
		HelpedLink: "是的，有帮助：", DidntLink: "没有，我需要人工：", ReplyAnyway: "您也可以直接回复这封邮件。",
		AskTitle: "我们的回答有帮助吗？", About: "关于您的消息“%s”。", Yes: "是的，有帮助", No: "没有，我需要人工",
		ThanksTitle: "感谢您的反馈", ThanksBody: "很高兴对您有帮助。如需更多帮助，随时回复这封邮件。",
		StillNeed: "我还是需要人工", PersonTitle: "将由人工回复您",
		Passed: "我们已将您的问题转给 %s，他们会通过邮件回复您。", Already: "您已经请求了人工服务，%s 会通过邮件回复您。",
		ExpiredTitle: "此链接已失效", ExpiredBody: "请回复您收到的邮件，会有人阅读。",
	},
	"ko": {
		ReachPerson: "이 이메일에 답장하시면 담당자가 답변드립니다.",
		Written:     "이 답변은 %s의 도움말 문서를 바탕으로 AI가 작성했습니다.", Question: "질문에 대한 답이 되었나요?",
		HelpedLink: "네, 도움이 되었습니다:", DidntLink: "아니요, 담당자가 필요합니다:", ReplyAnyway: "이 이메일에 바로 답장하셔도 됩니다.",
		AskTitle: "답변이 도움이 되었나요?", About: "보내 주신 메시지 “%s” 관련입니다.", Yes: "네, 도움이 되었습니다", No: "아니요, 담당자가 필요합니다",
		ThanksTitle: "알려 주셔서 감사합니다", ThanksBody: "도움이 되었다니 기쁩니다. 더 필요하신 것이 있으면 언제든 이메일에 답장해 주세요.",
		StillNeed: "역시 담당자가 필요합니다", PersonTitle: "담당자가 답변드립니다",
		Passed: "질문을 %s에 전달했습니다. 이메일로 답변드립니다.", Already: "이미 담당자를 요청하셨습니다. %s에서 이메일로 답변드립니다.",
		ExpiredTitle: "이 링크는 더 이상 작동하지 않습니다", ExpiredBody: "받으신 이메일에 답장해 주시면 담당자가 읽습니다.",
	},
	"vi": {
		ReachPerson: "Hãy trả lời email này và một người sẽ trả lời bạn.",
		Written:     "Câu trả lời này do AI viết từ các bài hướng dẫn của %s.", Question: "Câu trả lời có giải đáp được thắc mắc của bạn không?",
		HelpedLink: "Có, đã giúp được:", DidntLink: "Không, tôi cần người hỗ trợ:", ReplyAnyway: "Hoặc chỉ cần trả lời email này.",
		AskTitle: "Câu trả lời có giúp được bạn không?", About: "Về tin nhắn “%s” của bạn.", Yes: "Có, đã giúp được", No: "Không, tôi cần người hỗ trợ",
		ThanksTitle: "Cảm ơn bạn đã cho biết", ThanksBody: "Rất vui vì đã giúp được bạn. Hãy trả lời email bất cứ lúc nào nếu cần thêm.",
		StillNeed: "Tôi vẫn cần người hỗ trợ", PersonTitle: "Một người sẽ trả lời bạn",
		Passed: "Chúng tôi đã chuyển câu hỏi của bạn cho %s. Họ sẽ trả lời qua email.", Already: "Bạn đã yêu cầu người hỗ trợ. %s sẽ trả lời qua email.",
		ExpiredTitle: "Liên kết này không còn dùng được", ExpiredBody: "Hãy trả lời email bạn đã nhận và một người sẽ đọc.",
	},
	"pl": {
		ReachPerson: "Odpowiedz na tę wiadomość, a odpowie Ci człowiek.",
		Written:     "Tę odpowiedź napisała AI na podstawie artykułów pomocy %s.", Question: "Czy odpowiedziała na Twoje pytanie?",
		HelpedLink: "Tak, pomogła:", DidntLink: "Nie, potrzebuję człowieka:", ReplyAnyway: "Możesz też po prostu odpowiedzieć na tę wiadomość.",
		AskTitle: "Czy nasza odpowiedź pomogła?", About: "W sprawie Twojej wiadomości „%s”.", Yes: "Tak, pomogła", No: "Nie, potrzebuję człowieka",
		ThanksTitle: "Dziękujemy za informację", ThanksBody: "Cieszymy się, że pomogła. Odpowiedz na wiadomość, jeśli potrzebujesz czegoś więcej.",
		StillNeed: "Jednak potrzebuję człowieka", PersonTitle: "Odpowie Ci człowiek",
		Passed: "Przekazaliśmy Twoje pytanie do %s. Odpowiedź przyjdzie e-mailem.", Already: "Już poprosiłeś o człowieka. %s odpowie e-mailem.",
		ExpiredTitle: "Ten link już nie działa", ExpiredBody: "Odpowiedz na otrzymaną wiadomość, a przeczyta ją człowiek.",
	},
	"sv": {
		ReachPerson: "Svara på det här mejlet så svarar en person.",
		Written:     "Det här svaret skrevs av AI utifrån %s hjälpartiklar.", Question: "Fick du svar på din fråga?",
		HelpedLink: "Ja, det hjälpte:", DidntLink: "Nej, jag behöver en person:", ReplyAnyway: "Eller svara bara på det här mejlet.",
		AskTitle: "Hjälpte vårt svar?", About: "Om ditt meddelande ”%s”.", Yes: "Ja, det hjälpte", No: "Nej, jag behöver en person",
		ThanksTitle: "Tack för att du berättade", ThanksBody: "Vad bra att det hjälpte. Svara på mejlet när som helst om du behöver mer.",
		StillNeed: "Jag behöver ändå en person", PersonTitle: "En person svarar dig",
		Passed: "Vi har skickat din fråga vidare till %s. Du får svar via mejl.", Already: "Du har redan bett om en person. %s svarar via mejl.",
		ExpiredTitle: "Länken fungerar inte längre", ExpiredBody: "Svara på mejlet du fick så läser en person det.",
	},
	"ru": {
		ReachPerson: "Ответьте на это письмо, и вам ответит человек.",
		Written:     "Этот ответ написал ИИ на основе справочных статей %s.", Question: "Он ответил на ваш вопрос?",
		HelpedLink: "Да, помогло:", DidntLink: "Нет, мне нужен человек:", ReplyAnyway: "Или просто ответьте на это письмо.",
		AskTitle: "Наш ответ помог?", About: "По вашему сообщению «%s».", Yes: "Да, помогло", No: "Нет, мне нужен человек",
		ThanksTitle: "Спасибо, что сообщили", ThanksBody: "Рады, что помогло. Ответьте на письмо в любое время, если понадобится что-то ещё.",
		StillNeed: "Всё-таки нужен человек", PersonTitle: "Вам ответит человек",
		Passed: "Мы передали ваш вопрос в %s. Вам ответят по электронной почте.", Already: "Вы уже попросили человека. %s ответит вам по электронной почте.",
		ExpiredTitle: "Эта ссылка больше не работает", ExpiredBody: "Ответьте на полученное письмо, и его прочитает человек.",
	},
}

// Languages are the languages Text has, the help center's.
func Languages() []string {
	out := make([]string, 0, len(texts))
	for key := range texts {
		out = append(out, key)
	}
	return out
}

// KeyFor is the language of locale Text has: itself, else its base language (fr-CA reads fr), else en.
func KeyFor(locale string) string {
	key := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(locale), "_", "-"))
	if _, ok := texts[key]; ok {
		return key
	}
	if base, _, ok := strings.Cut(key, "-"); ok {
		if _, found := texts[base]; found {
			return base
		}
	}
	return "en"
}

// TextFor is the words in locale's language (KeyFor).
func TextFor(locale string) Text { return texts[KeyFor(locale)] }

// FromAcceptLanguage is the first language of an Accept-Language header Text has, else en.
func FromAcceptLanguage(header string) string {
	for _, part := range strings.Split(header, ",") {
		tag, _, _ := strings.Cut(strings.TrimSpace(part), ";")
		if tag == "" || tag == "*" {
			continue
		}
		if key := KeyFor(tag); key != "en" || strings.HasPrefix(strings.ToLower(tag), "en") {
			return key
		}
	}
	return "en"
}
