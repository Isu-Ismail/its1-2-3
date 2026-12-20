package main

import (
	"fmt"

	"ctrlv/service"
)

// printExamples prints the example config, the example prompt and a short "how it works" guide.
// The text is static (built from the defaults, never from the user's file), so `ctrlv example`
// and the end of `ctrlv -h` always show the same thing.
func printExamples() {
	fmt.Println("Example config (ctrlv config opens the real file):")
	fmt.Println("--------------------------------------------------")
	fmt.Println(service.ExampleConfigJSON())
	fmt.Println()
	fmt.Println("Example prompt (custom_prompt):")
	fmt.Println("--------------------------------------------------")
	fmt.Println("  [EDIT] what you expect to be shown (replace the <...> parts):")
	fmt.Println("    You will be shown screenshots of questions. Subject: <SUBJECT, e.g. Python programming>.")
	fmt.Println("    Question type: <QUESTION TYPE, e.g. multiple choice with options A-D, 1 to 4 questions per screenshot>.")
	fmt.Println()
	fmt.Println("  [KEEP] reply format, fixed (ctrlv reads the answer from blink:N or blink:N:M):")
	fmt.Println("    Reply with ONLY this format and no explanation: blink:N where N is the answer number")
	fmt.Println("    (A=1, B=2, C=3, D=4), for example blink:2. For several questions, answer in the order shown")
	fmt.Println("    and join the numbers with colons, for example blink:3:4 means question 1 = 3 (C) and")
	fmt.Println("    question 2 = 4 (D).")
	fmt.Println()
	fmt.Println("How it works:")
	fmt.Println("--------------------------------------------------")
	fmt.Println("  1. ctrlv config                      Set provider (+ api_key, or provider \"antigravity\" with")
	fmt.Println("                                       model \"hydrogen:medium\" and no key) and paste the prompt above.")
	fmt.Println("  2. ctrlv standalone -l               Start in the background with LED answers.")
	fmt.Println("  3. S, S, S                           Each S stacks one screenshot in RAM (nothing is sent).")
	fmt.Println("  4. X                                 Sends all stacked screenshots to the AI in one request.")
	fmt.Println("  5. Read the answer from the LED:     blink:2    -> one long blink, then 2 short blinks")
	fmt.Println("                                       blink:3:4  -> long, 3 short, long, 4 short")
	fmt.Println("  6. Z replays the last LED answer, D deletes stacked screenshots, Q hides the overlay (-s).")
	fmt.Println("  Without -l the answer is copied to the clipboard instead.")
	fmt.Println("  The LED key (led_choice) must differ from toggle_command.")
	fmt.Println("  Old or broken config files are repaired automatically on every run.")
}
