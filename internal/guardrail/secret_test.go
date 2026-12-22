package guardrail

import "testing"

func TestValidateContent(t *testing.T) {
	safeInputs := []string{
		"HR 파이프라인(hris-portal) 빌드 #20261217.1 실패, 오류 코드 AADSTS7000222 (client secret 만료)",
		"Azure Key Vault 서비스 연결 갱신 요청드립니다. app_id=12345678-aaaa-bbbb-cccc-1234567890ab",
	}
	for _, s := range safeInputs {
		if err := ValidateContent(s); err != nil {
			t.Errorf("expected safe content to pass, got error: %v", err)
		}
	}

	blockedInputs := []string{
		"-----BEGIN RSA PRIVATE KEY-----\nMIIEpA...",
		"aws key is AKIAIOSFODNN7EXAMPLE",
		"token: ghp_abcdefghijklmnopqrstuvwxyz123456",
		"key is sk-ant-api03-abcdefghijklmnopqrstuvwx",
		"DefaultEndpointsProtocol=https;AccountName=foo;AccountKey=123456789012345678901234567890==",
		`client_secret="SuperSecretValue123456"`,
	}
	for _, s := range blockedInputs {
		if err := ValidateContent(s); err == nil {
			t.Errorf("expected secret content to be blocked: %q", s)
		}
	}
}
