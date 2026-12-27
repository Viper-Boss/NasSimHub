package smsclass

import "testing"

func TestDetails(t *testing.T) {
	for _, x := range []struct{ text, topic, item, value string }{
		{"【海岬银行】本月账单 ￥1,234.56，到期还款日为2026年12月30日", "bank", "repay_due", "2026年12月30日"},
		{"【物流】您的包裹已到驿站，取件码：3-12-519", "courier", "pickup", "3-12-519"},
		{"航班 MU5123 已取消", "travel", "flight", "MU5123"},
		{"【铁路12306】您购买的G1234次列车，检票口A1", "travel", "train", "G1234"},
		{"电费通知，请于1月2日前缴费", "bill", "payment_due", "1月2日"},
	} {
		d := Extract(x.text)
		if !d.Has(x.topic) || len(d.Items) != 1 || d.Items[0] != (Fact{x.item, x.value}) {
			t.Fatal(x, d)
		}
	}
	d := Extract("【示例银行】支付验证码 678981，账户支出12.30元，卡余额￥1,234.56。2分钟内有效。")
	if !d.Has("purchase") || d.Code != "678981" || d.Lifetime != 120 || !d.Explicit || d.Purpose != "payment" || d.Template("折扣折扣折扣折扣") != "" || len(d.Amounts) != 2 || d.Amounts[0] != 1230 || d.Amounts[1] != 123456 {
		t.Fatal(d)
	}
	if d := Extract("Code is X0017 for login, expires in 90 seconds"); d.Code != "X0017" || d.Lifetime != 90 || d.Purpose != "login" {
		t.Fatal(d)
	}
	if d := Extract("【网站】12345是您的验证码，20分钟后重试"); d.Lifetime != 300 || d.Explicit {
		t.Fatal(d)
	}
	for _, s := range []string{"取件码 2486", "订单 G1123", "验证码123456789", "12345678909 是您的验证码", "your code below", "验证码 000012341234"} {
		d := Extract(s)
		if d.Code != "" || d.Has("code") {
			t.Fatal(s, d)
		}
	}
	for _, s := range []string{"1.111", "12,1", "-9", "1e7", "200亿元", "1.2 0"} {
		if _, ok := Fen(s); ok {
			t.Fatal(s)
		}
	}
	a, b := "春季折扣专场！领取10元优惠券 https://example.invalid/123 退订回T", "春季折扣专场领取99元优惠券 https://example.invalid/abc 退订回T"
	if x := Extract(a).Template(a); x == "" || x != Extract(b).Template(b) {
		t.Fatal(x)
	}
}
