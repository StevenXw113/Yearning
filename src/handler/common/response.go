package common

type Resp struct {
	Payload any    `json:"payload"`
	Code    int    `json:"code"`
	Text    string `json:"text"`
}

func SuccessPayload(payload any) Resp {
	return Resp{Payload: payload, Code: 1200}
}

func SuccessPayLoadToMessage(text string) Resp {
	return Resp{Text: text, Code: 1200}
}

func ERR_COMMON_MESSAGE(err error) Resp {
	if err == nil {
		return Resp{Code: 5555}
	}
	return ERR_COMMON_TEXT_MESSAGE(err.Error())
}

func ERR_COMMON_TEXT_MESSAGE(text string) Resp {
	return Resp{Code: 5555, Text: text}
}
