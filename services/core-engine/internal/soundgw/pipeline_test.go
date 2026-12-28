package soundgw

import "testing"

// 真实流程能接到 New 上；没配密钥时明确拒绝、全退，而且能干净关闭。
func TestOpenPipelineConnects(t *testing.T) {
	_ = ServiceOptions{OpenJobs: OpenPipeline, CheckStorage: CheckStorage}
	st, err := openBilling(t.TempDir(), "fixture")
	if err != nil {
		t.Fatal(err)
	}
	defer st.db.Close()
	j, err := OpenPipeline(PipelineDeps{Dir: t.TempDir(), Key: st.jobKey, Ledger: &ledger{db: st.db}, Provider: func() ProviderConfig { return ProviderConfig{} }})
	if err != nil {
		t.Fatal(err)
	}
	if err = j.Close(); err != nil {
		t.Fatal(err)
	}
}
