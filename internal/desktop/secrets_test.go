package desktop

import (
	"math/rand"
	"strings"
	"testing"
)

// What a member writes, in the shapes members write it: a credential is
// taken for one, and a plain sentence is not, also one with digits, names,
// commit ids, versions, ticket keys, paths or a Chinese clause. secretIn is
// the one check before a note is kept (from the assistant and from the page)
// and before a value of a connector's field that is not marked secret is
// proposed.
func TestWhatLooksLikeACredential(t *testing.T) {
	// Each credential is cut in two where it is written, or made of the
	// stand-ins in standins_test.go, so that no line of the source reads like
	// a password, a key or a token someone left behind; the check sees it
	// whole when the test runs.
	credentials := []string{
		// Named and followed by a value.
		"my Jira password is: hun" + "ter2",
		"Remember that my Jira password is: hun" + "ter2",
		"password is : hun" + "ter2",
		"The deploy password is hun" + "ter2!",
		"The Jira password is hun" + "ter2",
		`password="hun` + `ter2"`,
		"password: hun" + "ter2",
		"password : hun" + "ter2",
		"The token for CI is: abc" + "123def",
		"The wifi password is Sun" + "flower#42",
		"My VPN password: Tr0ub" + "4dor&3",
		"password=hun" + "ter2",
		"The database password is P@ss" + "w0rd!",
		"SSH key passphrase is blue" + "42sky",
		"The Jira API token is ATATT3x" + "FfGF0abc123def456",
		"client_secret: 8Q~xyz" + "123abcDEF",
		"pw: hun" + "ter2!",
		"PW = hun" + "ter2",
		"passcode: 48" + "21",
		"passcode is 48" + "21",
		"PIN: 48" + "21",
		"The access code is 482" + "913",
		"my password - hun" + "ter2",
		"my password (hun" + "ter2)",
		"The admin login is admin / Adm1n" + "!2026",
		"Jira login: jx / hun" + "ter2",
		"The passwords are: Summer" + "2026, Winter" + "2026",
		"tokens are: abc" + "123def",
		// Digits with marks between, and a $ before small letters, as written:
		// not a date, a length or a variable's name.
		"The alarm password is 2580" + "-1397",
		"WiFi password: 8765" + ".4321",
		"PIN: 12-34" + "-56",
		"密码是 1234" + "-5678",
		"my password is $ecret" + "123",
		"password: $uper" + "man99",
		"The safe password is 7-" + "eleven",
		// Named for an address or a login.
		"the password for admin@example.com is Hun" + "ter2!",
		"The password for jx@corp is Tr0ub" + "4dor&3",
		"Password for https://jira.example.com: Hun" + "ter2!",
		"The token for https://ci.example.com/api is abc123" + "def456",
		"Password for jx: hun" + "ter2!",
		// A year-like PIN with no word after it, or a word that reads on.
		"PIN: 20" + "26",
		"The side door PIN is 20" + "14 for now",
		"门禁密码是 20" + "19，别外传",
		"门禁密码 25" + "80",
		"VPN 密码 Summer" + "2026!",
		"Authorization: Bearer abcdEFGH" + "ijklMNOPqrst",
		// Written before its name.
		"Use hun" + "ter2 as the deploy password",
		"Use hun" + "ter2 as the password for staging.",
		"hun" + "ter2 is my Jira password",
		"Tr0ub" + "4dor&3 is the wifi password.",
		"48" + "21 is my PIN",
		// By its shape.
		"My API key is sk" + "-live-9f8e7d6c5b4a3f2e1d0c",
		"Our Stripe key is sk_" + "live_" + strings.Repeat("aB3", 8),
		"pk" + "_live_51H8xYzAbCdEfGhIjKlMnOpQr",
		"github token: " + standInToken,
		"GitLab token gl" + "pat-xxxxxxxxxxxxxxxxxxxx",
		"slack bot token xox" + "b-123456789012-1234567890123-AbCdEfGhIjKlMnOpQrStUvWx",
		"npm token np" + "m_abcdefghijklmnopqrstuvwxyz0123456789",
		"Google API key AI" + "zaSyD-" + strings.Repeat("x0Y", 11),
		"Telegram bot 123456789:AA" + strings.Repeat("x0Y", 11),
		"twilio auth token 4c7b1d2e3f4a5b6c" + "7d8e9f0a1b2c3d4e",
		"Use " + standInAccessKey + " for uploads",
		"session = " + standInRun,
		"Sign uploads with wJalrXUtnFEMI/K7MD" + "ENG/bPxRfiCYEXAMPLEKEY",
		"aws_secret_access_key = wJalrXUtnFEMI/K7MD" + "ENG/bPxRfiCYEXAMPLEKEY",
		"DefaultEndpointsProtocol=https;AccountName=acct;AccountKey=" + strings.Repeat("Ab3x", 10) + "/" + strings.Repeat("Yz7Q", 11) + "==;EndpointSuffix=core.windows.net",
		"Bearer ey" + "JhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0In0.abc123def456",
		"Authorization: Bearer abcdEFGH1234" + "ijklMNOP5678",
		"Authorization: Basic dXNlcjpw" + "YXNzd29yZA==",
		"Post to https://hooks.slack.com/" + "services/T00000000/B00000000/XXXXXXXXXXXXXXXXXXXXXXXX",
		"Alerts go to https://discord.com/api/web" + "hooks/123456789012345678/AbCdEf-ghIJkl_mnOPqrsTUvwxYZ0123456789abcdef",
		"-----BEGIN OPENSSH PRIVATE" + " KEY-----",
		"-----BEGIN RSA PRIVATE" + " KEY-----",
		"-----BEGIN PGP PRIVATE" + " KEY BLOCK-----",
		"The billing database is " + withPassword("postgres", "jx", standInPassword, "db.example.com:5432/billing"),
		// Chinese.
		"密码是 Tr0ub" + "4dor&3",
		"密码是Tr0ub" + "4dor&3，别告诉别人",
		"我的Jira密码是hun" + "ter2",
		"我的密码是hun" + "ter2，记住它",
		"数据库密码：P@ss" + "w0rd!",
		"wifi密码是 Sun" + "flower42",
		"VPN 密码 Tr0ub" + "4dor3",
		"支付密码 482" + "193",
		"令牌为" + standInToken,
		"接口密钥: sk" + "-abc123def456ghi789jkl",
		"密碼：「Tr0ub" + "4dor&3」",
		"門禁密碼係 48" + "21",
		"PIN码：48" + "21",
		"用 hun" + "ter2 作为部署密码",
		"用hun" + "ter2当作测试环境的密码",
		"hun" + "ter2是我的密码",
		"门禁密码是48" + "21",
		"Jira 的 PIN 是 48" + "21",
		"账号：jx / hun" + "ter22",
		"賬號 admin / Adm1n" + "!2026",
		"帳號: jx / Hun" + "ter2!",
		"账户 jx/hun" + "ter22",
		"登录 jx / hun" + "ter22",
		"Jira 登錄：jx / Tr0ub" + "4dor",
		"账号和密码：jx / hun" + "ter22",
		"Login for Jira: jx / hun" + "ter2",
		"The login for the staging Jira is jx / hun" + "ter2",
		"Jira login (staging): jx / Hun" + "ter2!",
	}
	plain := []string{
		"The password is rotated monthly; ask Dana for the new one.",
		"The password is: whatever Dana says it is",
		"PR descriptions follow my template in docs/pr-template.md.",
		"Reply in German, and round totals to the nearest hundred.",
		"发票相关的问题都先看 billing 项目。",
		"The API key is rotated every 90 days",
		"API keys are rotated every 90 days.",
		"The password is 16-character minimum",
		"Passwords must have 12 characters, a digit and a symbol.",
		"The password manager we use is 1Password.",
		"The token for CI is stored in the vault under ci/deploy.",
		"Store the token in the CI variable DEPLOY_TOKEN_2026.",
		"Our secret is: ship small, ship often, 2 releases a week.",
		"The secret santa draw is on 12 December.",
		"The access code for the meeting room is on the door.",
		"PIN reset takes 2 days.",
		"My GitHub login is jxu-2026.",
		"Use 1Password as the password manager.",
		"Use v2 as the default API version.",
		"Use hun" + "ter2 as the example in the docs.",
		"The Bearer token header goes in every request.",
		"Basic plan customers get 5 seats.",
		"Use pk_columns_for_invoice_tables as the index",
		"Reports are saved as quarterly_business_review_2026_q4_final.xlsx",
		"Ask in the Slack channel #team-platform-engineering-oncall-2026",
		"Exports go to the bucket billing-exports-2026-eu-west-1-prod-archive.",
		"Deploy into the namespace billing-prod-eu-west-1-2026-blue-green-v2.",
		"Name files like invoice_2026_12_10_customer_acme_corporation.pdf",
		"The commit is 9f86d081884c7d659a2feaa0c55ad015a3bf4f1b",
		"The fix is in commit 9f86d08 on main.",
		"The service is in src/main/java/com/example/billing/InvoiceService2Impl.java",
		"Reports go in Projects/2026/Q4/Reports/FinalSummary2026.",
		"Branch names start with jx/ and the ticket key, e.g. jx/PROJ-1234-fix-login.",
		"Version 2.14.3 is the one we ship; 2.15.0-rc1 is still in testing.",
		"Jira tickets for billing are under BILL-1234 and BILL-1240.",
		"Deploy to staging with make deploy ENV=staging2.",
		"Use Python 3.12 and Node 20 for new services.",
		"Logs live in /var/log/billing/2026/ on the build host.",
		"The release checklist is at docs/release/checklist_v2_2026.md",
		"Meetings with Anna Schmidt are on Tuesdays at 10:30.",
		"Our AWS account is 123456789012 in eu-west-1.",
		"The image is registry.example.com/team/billing-api:2026.12.10-3",
		"Run the nightly job with --since=2026-01-01.",
		"Our 2FA uses the Authenticator app; codes change every 30 seconds.",
		"The build number is 20261210.3",
		"The password policy is: 12+ characters",
		"The token is valid for 3600s.",
		"PIN codes are 4 digits.",
		"Token: 2026 roadmap",
		"API key: 2026 rotation done",
		"Use Node20 as the token runtime",
		"1Password is my password manager",
		"Port 8443 is the one our token service uses",
		"password reset link: https://example.com/reset?id=42",
		"The token for https://ci.example.com is stored in the vault",
		"Password for jx@example.com: see 1Password",
		"The password for https://jira.example.com is in the team vault under jira-2026.",
		"token=${CI_TOKEN}",
		"password: $DB_PASSWORD",
		"password=%DB_PASS%",
		"Token: 2026-12-31 expiry",
		"Password: 31/12/2026 is when it expires",
		"The passphrase is 4-word minimum",
		"Login with SSO / Okta",
		"Sign-in page: /auth/v2/login",
		"Login help is in docs/login-2026.md",
		"Login latency target: p50 / p99<300ms",
		"Node version pin: v20.11.1",
		"Pin: v1.2.3 until the bug is fixed",
		"Password: 2026 rotation plan",
		"Passwords - 2026 audit",
		"PIN: 2026 rollout",
		"Auth: Basic AuthenticationHandler for the admin API",
		"We use Bearer JwtBearerDefaults.AuthenticationScheme",
		"We moved from Basic SingleSignOn to OAuth.",
		"登录页面在 /auth/v2/login",
		"登录 SSO / Okta 都可以",
		"账号申请流程见 docs/account-2026.md",
		"账号权限见 wiki/access-2026",
		"Basic authentication with LDAP2 directory",
		"SHA256: e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
		"InvoiceServiceImplementationFactory2 does the work",
		"Season pass: 2026-2027",
		// Chinese.
		"密码是每90天更换一次的。",
		"密码是每3个月更换一次",
		"令牌是在1Password里保存的",
		"口令是每周一早上9点站会",
		"密码是 每90天更换一次的。",
		"密码每90天更换一次。",
		"密码是每月更换一次的。",
		"令牌过期时间是 24 小时。",
		"密码规则：至少12位，包含数字和符号。",
		"密码：见 1Password 里的 Jira 条目",
		"密码为空时会提示重新设置2次",
		"token 的有效期为 3600 秒",
		"提交记录 9f86d08 修复了登录问题",
		"收到客户密码重置请求时，先核实身份。",
		"周报每周五下午5点前发给王经理。",
		"项目代号是 Phoenix2026，对外不要提。",
		"测试环境的地址是 https://staging.example.com:8443/billing",
		"版本2.0是我们的密码学库",
		"密碼要每90日換一次。",
		"用 Python3 做密码学实验",
		"用 Go1.22 做令牌桶限流",
		"我们用 sha256 当作密码哈希",
		"令牌是2026年签发的",
		"密码要求：8位以上，含大小写",
		"PIN码是6位数字",
		"密码是2026年改的",
		"门禁密码是2026年新换的",
		"密码 2026 年起每季度更换",
		"VPN 密码 2026 年起每季度更换",
		"重置密码 SOP_v2 在 wiki 上",
		"密码 checklist-2026 在共享盘",
	}
	// Refused on purpose, as the README says: a long run of letters and
	// digits mixed cannot be told from a key.
	refusedAnyway := []string{
		"Our tenant is 123e4567-e89b-12d3-a456-426614174000",
		"Release 1.4 was cut at 9f86d081884c7d659a2feaa0c55ad015a3bf4f1b",
	}
	// Not caught, as the README says: a value that is a plain word, or plain
	// words joined, after its name; a short code with no name; in English, a
	// value after its name with a space alone.
	notCaught := []string{
		"The wifi password is sun" + "shine",
		"db password: correct-horse" + "-battery-staple",
		"The door code is 48" + "21",
		"Jira password hun" + "ter2",
	}
	missed, wrong := 0, 0
	for _, text := range append(credentials, refusedAnyway...) {
		if secretIn(text) == "" {
			missed++
			t.Errorf("not taken for a credential: %q", text)
		}
	}
	for _, text := range append(plain, notCaught...) {
		if what := secretIn(text); what != "" {
			wrong++
			t.Errorf("taken for %s: %q", what, text)
		}
	}
	t.Logf("%d credentials, %d missed; %d plain sentences, %d taken for one", len(credentials)+len(refusedAnyway), missed, len(plain)+len(notCaught), wrong)
	// The refusal names what it is, in words the model passes on.
	for _, text := range credentials {
		if what := secretIn(text); what != "" && !strings.HasPrefix(what, "a") {
			t.Errorf("%q is called %q", text, what)
		}
	}
}

// A key as AWS and Azure make them, base64 with a slash in it, is taken for
// one also when a piece between two slashes is a small word or nothing
// ("…AKk/c//2"): out of thousands made at random, hardly any is missed.
func TestABase64KeyWithASlashIsTakenForOne(t *testing.T) {
	const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"
	r := rand.New(rand.NewSource(1))
	for _, n := range []int{40, 88} {
		keys, missed := 0, 0
		example := ""
		for keys < 4000 {
			b := make([]byte, n)
			for i := range b {
				b[i] = alphabet[r.Intn(len(alphabet))]
			}
			key := string(b)
			if !strings.Contains(key, "/") || !strings.ContainsAny(key, "0123456789") {
				continue
			}
			keys++
			if secretIn("Sign uploads with "+key) == "" {
				missed++
				if example == "" {
					example = key
				}
			}
		}
		t.Logf("%d keys of %d characters with a slash and a digit, %d missed", keys, n, missed)
		if missed*200 > keys {
			t.Errorf("of %d keys of %d characters with a slash and a digit, %d were missed (more than one in 200), e.g. %s", keys, n, missed, example)
		}
	}
}
