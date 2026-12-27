// SPDX-License-Identifier: AGPL-3.0-only
package httpapi

import (
	"math"
	"regexp"
	"strings"
)

type speechCue struct {
	Start float64 `json:"start"`
	End   float64 `json:"end"`
	Text  string  `json:"text"`
}

// Accept actual service timings only. A plain transcript must not make
// approximate highlights look like word-level timestamps.
func verifiedCues(raw []speechCue) []speechCue {
	if len(raw) > 1000 {
		return nil
	}
	out := []speechCue{}
	end := 0.0
	chars := 0
	for _, cue := range raw {
		cue.Text = strings.TrimSpace(cue.Text)
		chars += len([]rune(cue.Text))
		if math.IsNaN(cue.Start+cue.End) || cue.Start < end || cue.End <= cue.Start || cue.End > 86400 || cue.Text == "" || chars > 12000 {
			return nil
		}
		end = cue.End
		out = append(out, cue)
	}
	return out
}

var sensitiveVoice = regexp.MustCompile("(?i)验证码|一次性密码|口令|密码|账号|身份证|银行卡|OTP|passcode|password|verification code")
var privateNumber = regexp.MustCompile("[0-9０-９](?:[ .-]*[0-9０-９]){3,}")
var actionWords = regexp.MustCompile("(?i)请|麻烦|别忘|记得|需要|回电|回复|取件|尽快|确认|安排|带上|提交|缴费|提醒|请于|please|remember to|call me|send me|need to")

func sentences(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return strings.ContainsRune("。！？；!?;\r\n", r) })
}
func safeBrief(s string) string {
	if sensitiveVoice.MatchString(s) {
		return "留言含有敏感内容，请登录网关查看。"
	}
	p := privateNumber.ReplaceAllString(strings.Join(strings.Fields(s), " "), "••••")
	r := []rune(p)
	return string(r[:min(len(r), 200)])
}
func extractTodos(s string) []string {
	var list []string
	seen := map[string]bool{}
	for _, v := range sentences(s) {
		v = strings.TrimSpace(v)
		if len(list) == 6 {
			break
		}
		if !actionWords.MatchString(v) || sensitiveVoice.MatchString(v) {
			continue
		}
		v = safeBrief(v)
		if v != "" && !seen[v] {
			seen[v] = true
			list = append(list, v)
		}
	}
	return list
}

// Local mode is extractive only. It never calls a second provider.
func localBrief(s string) string {
	parts := sentences(s)
	if len(parts) < 2 && len([]rune(s)) < 48 {
		return ""
	}
	return safeBrief(strings.Join(parts[:min(2, len(parts))], "。"))
}
