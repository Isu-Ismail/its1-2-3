package service

// ExamplePrompt is a ready-to-edit custom_prompt. The two <...> placeholders at the start say what the
// user expects to be shown; the reply-format part in the middle is fixed because ctrlv's LED parser
// (ParseBlinkCounts in led.go) depends on it.
const ExamplePrompt = "You will be shown screenshots of questions. Subject: <SUBJECT, e.g. Python programming>. " +
	"Question type: <QUESTION TYPE, e.g. multiple choice with options A-D, 1 to 4 questions per screenshot>. " +
	"Reply with ONLY this format and no explanation: blink:N where N is the answer number (A=1, B=2, C=3, D=4), " +
	"for example blink:2. For several questions, answer in the order shown and join the numbers with colons, " +
	"for example blink:3:4 means question 1 = 3 (C) and question 2 = 4 (D)."

// ExampleConfigJSON returns a fresh example config built from the defaults. It never reads the user's
// file, so it is the same every time, and it always lists every current key.
func ExampleConfigJSON() string {
	cfg := defaultAppConfig()
	cfg.APIKey = "YOUR_API_KEY"
	cfg.CustomPrompt = ExamplePrompt
	data, err := marshalConfig(cfg)
	if err != nil {
		return "{}"
	}
	return string(data)
}
