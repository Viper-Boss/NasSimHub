// SPDX-License-Identifier: AGPL-3.0-only
package smsclass

import (
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// Details describes local hints, never an authenticated sender, bill or flight.
// Notification priorities still use Classify. No credential or cluster key is
// added to notification logs by the search code.
type Details struct {
	Topics   []string `json:"topics"`
	Platform string   `json:"platform,omitempty"`
	Amounts  []int64  `json:"amounts_fen,omitempty"`
	Items    []Fact   `json:"items,omitempty"`
	Code     string   `json:"code,omitempty"`
	Purpose  string   `json:"purpose,omitempty"`
	Lifetime int      `json:"lifetime_seconds,omitempty"`
	Explicit bool     `json:"explicit_lifetime,omitempty"`
}
type Fact struct {
	Kind  string `json:"kind"`
	Value string `json:"value"`
}

var signature = regexp.MustCompile(`【([^】\r\n]{1,24})】`)
var credential = regexp.MustCompile(`(?i)(?:验证码|校验码|动态密码|动态码|交易码|授权码|(?:\b(?:verification code|security code|one[- ]time (?:code|password)|otp|code)\b)(?:\s+is)?[：:\s-])[：:\s，,是为-]{0,8}([a-z0-9]{4,8})(?:[^a-z0-9]|$)`)
var reversed = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])([a-z0-9]{4,8})\s*(?:是您的|为您的|is your)\s*(?:验证码|校验码|verification code|security code|OTP)`)
var life = regexp.MustCompile(`(?i)(?:有效期?(?:为)?[：:]?|\bvalid for|\bexpires? in)?\s*(\d{1,6})\s*(分钟|小时|秒钟?|minutes?|mins?|seconds?|secs?|hours?)\s*(内有效|后失效|内使用|内输入|内完成|有效|后过期|内过期)?`)
var topics = []struct {
	id string
	re *regexp.Regexp
}{
	{"security", regexp.MustCompile(`(?i)异地登录|登录提醒|安全提醒|风险提示|冻结|盗用|异常登录|密码修改|修改密码|安全验证|重置密码|unusual activity|security alert|login alert`)},
	{"courier", regexp.MustCompile(`(?i)取件码|提货码|快递|快件|驿站|包裹|配送|揽收|顺丰|中通|圆通|菜鸟|快递柜|pickup code|parcel`)},
	{"bill", regexp.MustCompile(`(?i)账单|帐单|应还|还款日|还款日期|到期还款|缴费|电费通知|水费通知|月结单|statement due|bill due`)},
	{"travel", regexp.MustCompile(`(?i)航班|航空|登机|登车|车次|检票|火车票|铁路|高铁|12306|出行|flight\s*[a-z0-9]{2}\d`)},
	{"purchase", regexp.MustCompile(`(?i)消费|支付|付款|支出|扣款|交易|退款|入账|商户|订单|purchase|payment`)},
	{"bank", regexp.MustCompile(`(?i)银行|储蓄卡|借记卡|信用卡|账户余额|银行卡|\bbank\b`)},
	{"carrier", regexp.MustCompile(`中国移动|中国联通|中国电信|话费|套餐|流量`)},
	{"promo", regexp.MustCompile(`(?i)退订|回复\s*TD|优惠券|限时|unsubscribe|秒杀|折扣`)},
}
var money = regexp.MustCompile(`(?i)(?:人民币|[¥￥]|CNY|RMB)\s*(\d{1,12}(?:,\d{3}){0,3}(?:\.\d{1,2})?)(?:[^\d.,]|$)|(?:^|[^\d.,])(\d{1,12}(?:,\d{3}){0,3}(?:\.\d{1,2})?)\s*(?:元|圆|人民币|CNY|RMB)`)
var moneyValue = regexp.MustCompile(`^(?:\d{1,12}|\d{1,3}(?:,\d{3}){1,3})(?:\.\d{1,2})?$`)

func Fen(value string) (int64, bool) {
	if !moneyValue.MatchString(value) {
		return 0, false
	}
	whole, part, _ := strings.Cut(strings.ReplaceAll(value, ",", ""), ".")
	fen, err := strconv.ParseInt(whole+(part + "00")[:2], 10, 64)
	return fen, err == nil
}

const shortDate = `((?:20\d{2}[-/.年])?(?:0?[1-9]|1[0-2])[-/.月](?:3[01]|[12]\d|0?[1-9])(?:日|号)?)(?:[^\d]|$)`

var facts = []struct {
	id string
	re *regexp.Regexp
}{
	{"pickup", regexp.MustCompile(`(?i)(?:取件码|取货码|提货码|提取码|取件密码|pickup code)(?:是|为|is)?[：:\s【\[]*([a-z0-9]{1,9}(?:[-－]\d{1,8}){0,3})(?:[^a-z0-9-]|$)`)},
	{"flight", regexp.MustCompile(`(?i)(?:^|[^a-z0-9])([a-z][a-z0-9]\s?\d{3,4}|\d[a-z]\s?\d{3,4})(?:[^a-z0-9]|$)`)},
	{"train", regexp.MustCompile(`(?i)(?:^|[^a-z0-9])([gdcztkysp]\d{1,5})(?:[^a-z0-9]|$)`)},
	{"payment_due", regexp.MustCompile(`(?:缴费截止(?:日期|日|时间)?|缴费日期|请于|缴费日|缴费期限|截止日期|缴费至)[为是：:\s]*` + shortDate)},
	{"repay_due", regexp.MustCompile(`(?:还款日期|还款日|还款截止(?:日期|日)?|请于|到期日)[为是：:\s]*` + shortDate)},
}

func (d Details) Has(key string) bool {
	for _, v := range d.Topics {
		if v == key {
			return true
		}
	}
	return false
}
func Extract(text string) Details {
	if len(text) > 65536 {
		text = text[:65536]
	}
	var d Details
	if m := signature.FindStringSubmatch(text); m != nil {
		d.Platform = strings.TrimSpace(m[1])
	}
	for _, re := range []*regexp.Regexp{credential, reversed} {
		if m := re.FindStringSubmatch(text); m != nil && strings.ContainsAny(m[1], "0123456789") {
			d.Code = m[1]
			d.Purpose = "other"
			d.Topics = append(d.Topics, "code")
			lower := strings.ToLower(text)
			switch {
			case hasAny(lower, "支付", "付款", "交易", "payment", "purchase", "转账"):
				d.Purpose = "payment"
			case hasAny(lower, "密码重置", "重置", "修改密码", "找回", "reset"):
				d.Purpose = "reset"
			case hasAny(lower, "绑定", "换绑", "注册", "register", "sign up", "signup"):
				d.Purpose = "register"
			case hasAny(lower, "登录", "登陆", "log in", "login", "sign in", "sign-in"):
				d.Purpose = "login"
			}
			d.Lifetime = int((5 * time.Minute).Seconds())
			for _, m := range life.FindAllStringSubmatch(lower, 5) {
				if m[3] == "" && !hasAny(m[0], "有效", "valid", "expire") {
					continue
				}
				seconds, _ := strconv.Atoi(m[1])
				switch m[2][0] {
				case 'm':
					seconds *= 60
				case 'h':
					seconds *= 3600
				default:
					if m[2] == "分钟" {
						seconds *= 60
					} else if m[2] == "小时" {
						seconds *= 3600
					}
				}
				if seconds > 0 && seconds <= 86400 && (!d.Explicit || seconds < d.Lifetime) {
					d.Lifetime = seconds
					d.Explicit = true
				}
			}
			break
		}
	}
	for _, t := range topics {
		if t.re.MatchString(text) {
			d.Topics = append(d.Topics, t.id)
		}
	}
	if len(d.Topics) == 0 {
		d.Topics = []string{"normal"}
	}
	for _, m := range money.FindAllStringSubmatch(text, 12) {
		if fen, ok := Fen(m[1] + m[2]); ok {
			d.Amounts = append(d.Amounts, fen)
		}
	}
	for _, f := range facts {
		if f.id == "flight" && !hasAny(strings.ToLower(text), "航班", "航空", "登机", "flight") {
			continue
		}
		if f.id == "train" && !hasAny(text, "车次", "次列车", "检票", "铁路", "高铁", "12306", "车票", "火车") {
			continue
		}
		if f.id == "repay_due" && !hasAny(text, "还款", "应还") {
			continue
		}
		if f.id == "payment_due" && !hasAny(text, "缴费", "水费", "电费") {
			continue
		}
		for _, m := range f.re.FindAllStringSubmatch(text, 4) {
			v := strings.TrimSpace(m[1])
			if f.id == "pickup" && (len(v) < 3 || !strings.ContainsAny(v, "0123456789")) {
				continue
			}
			if v != d.Code {
				d.Items = append(d.Items, Fact{f.id, v})
			}
		}
	}
	return d
}
func hasAny(s string, values ...string) bool {
	for _, v := range values {
		if strings.Contains(s, v) {
			return true
		}
	}
	return false
}

var varying = regexp.MustCompile(`(?i)(?:https?://|www\.)[^\s，。；！]+|[\d０-９]+(?:[.,-]\d+)*`)

// Template folds prices, unique reference numbers, tracking links and spacing.
// Never cluster codes, financial or security messages or tiny fragments.
func (d Details) Template(text string) string {
	if d.Code != "" || d.Has("security") || d.Has("bank") || d.Has("bill") {
		return ""
	}
	if len(text) > 4096 {
		text = text[:4096]
	}
	normalized := strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, varying.ReplaceAllString(text, " "))
	if len([]rune(normalized)) < 8 {
		return ""
	}
	return normalized
}
