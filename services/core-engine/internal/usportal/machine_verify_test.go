package usportal

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"huahua-toolbox/core-engine/internal/auth"
	"huahua-toolbox/core-engine/internal/licensing"
)

func TestWebsiteMachineCodeVerificationRegistrationFlow(t *testing.T) {
	dir := t.TempDir()
	authSvc, err := auth.NewService(dir, "local")
	if err != nil {
		t.Fatalf("auth init: %v", err)
	}
	licEng, err := licensing.NewEngine(licensing.Config{DataDir: dir, Mode: "local"})
	if err != nil {
		t.Fatalf("licensing init: %v", err)
	}
	svc, err := NewService(Config{
		DataDir:   dir,
		Mode:      "local",
		Auth:      authSvc,
		Licensing: licEng,
	})
	if err != nil {
		t.Fatalf("usportal init: %v", err)
	}
	defer svc.Close()

	mux := http.NewServeMux()
	svc.RegisterRoutes(mux)

	// 1. Fetch local machine ID
	recLocal := httptest.NewRecorder()
	mux.ServeHTTP(recLocal, httptest.NewRequest(http.MethodGet, "/api/v1/portal/machine-code/local", nil))
	if recLocal.Code != http.StatusOK {
		t.Fatalf("expected 200 from machine-code/local, got %d: %s", recLocal.Code, recLocal.Body.String())
	}
	var localResp struct {
		OK        bool   `json:"ok"`
		MachineID string `json:"machineId"`
	}
	_ = json.Unmarshal(recLocal.Body.Bytes(), &localResp)
	if !localResp.OK || localResp.MachineID == "" {
		t.Fatalf("expected valid local machineId, got %+v", localResp)
	}

	// 2. Website issues verification code bound to that machine ID
	issueBody, _ := json.Marshal(map[string]string{"machineId": localResp.MachineID})
	recIssue := httptest.NewRecorder()
	mux.ServeHTTP(recIssue, httptest.NewRequest(http.MethodPost, "/api/v1/portal/machine-code/issue", bytes.NewReader(issueBody)))
	if recIssue.Code != http.StatusOK {
		t.Fatalf("expected 200 from issue, got %d: %s", recIssue.Code, recIssue.Body.String())
	}
	var issueResp struct {
		OK         bool   `json:"ok"`
		VerifyCode string `json:"verifyCode"`
	}
	_ = json.Unmarshal(recIssue.Body.Bytes(), &issueResp)
	if !issueResp.OK || issueResp.VerifyCode == "" {
		t.Fatalf("expected verifyCode, got %+v", issueResp)
	}

	// 3. Wrong machine ID must be rejected
	badRegBody, _ := json.Marshal(map[string]string{
		"username":   "creator_bad",
		"password":   "secret123",
		"machineId":  "HHM-AAAA-BBBB-CCCC-DDDD",
		"verifyCode": issueResp.VerifyCode,
	})
	recBad := httptest.NewRecorder()
	mux.ServeHTTP(recBad, httptest.NewRequest(http.MethodPost, "/api/v1/portal/auth/register-machine", bytes.NewReader(badRegBody)))
	if recBad.Code == http.StatusOK {
		t.Fatalf("expected mismatch machineId to fail, got 200")
	}

	// 4. Correct machine ID + website verification code succeeds & binds account
	okRegBody, _ := json.Marshal(map[string]string{
		"username":    "creator_v61",
		"password":    "secret123",
		"displayName": "花花创作者",
		"machineId":   localResp.MachineID,
		"verifyCode":  issueResp.VerifyCode,
	})
	recOK := httptest.NewRecorder()
	mux.ServeHTTP(recOK, httptest.NewRequest(http.MethodPost, "/api/v1/portal/auth/register-machine", bytes.NewReader(okRegBody)))
	if recOK.Code != http.StatusOK {
		t.Fatalf("expected 200 register-machine, got %d: %s", recOK.Code, recOK.Body.String())
	}
	var regResp AuthSuccessResponse
	_ = json.Unmarshal(recOK.Body.Bytes(), &regResp)
	if !regResp.OK || regResp.AccessToken == "" || regResp.User.Username != "creator_v61" {
		t.Fatalf("unexpected register response: %+v", regResp)
	}

	// 5. Reusing consumed verification code must fail
	reuseBody, _ := json.Marshal(map[string]string{
		"username":   "creator_reuse",
		"password":   "secret123",
		"machineId":  localResp.MachineID,
		"verifyCode": issueResp.VerifyCode,
	})
	recReuse := httptest.NewRecorder()
	mux.ServeHTTP(recReuse, httptest.NewRequest(http.MethodPost, "/api/v1/portal/auth/register-machine", bytes.NewReader(reuseBody)))
	if recReuse.Code == http.StatusOK {
		t.Fatalf("expected consumed code reuse to fail, got 200")
	}

	// 6. Verify Admin password setup + direct login
	if authSvc.HasPasswordAdmin() {
		t.Fatalf("expected no passworded admin initially")
	}
	adminU, adminTok, err := authSvc.SetupAdminAccount("siteboss", "adminPass123")
	if err != nil || adminTok == "" || adminU.Role != auth.RoleAdmin {
		t.Fatalf("SetupAdminAccount failed: %v", err)
	}
	if !authSvc.HasPasswordAdmin() {
		t.Fatalf("expected HasPasswordAdmin() true after setup")
	}
	loggedAdmin, tok2, err := authSvc.Login("siteboss", "adminPass123")
	if err != nil || tok2 == "" || loggedAdmin.Role != auth.RoleAdmin {
		t.Fatalf("Admin direct login failed: %v", err)
	}
}
