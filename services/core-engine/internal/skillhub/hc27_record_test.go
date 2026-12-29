package skillhub

import (
	"strings"
	"testing"
)

// HC-27：技能「入画布」只记次数；别人的本地私存技能，无论哪种方式都不能借导入接口读到。
func TestHC27SkillImportRecordAndPrivacy(t *testing.T) {
	svc, err := NewService(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	alice := Actor{UserID: "alice", Username: "alice", Role: "user", LoggedIn: true}
	bob := Actor{UserID: "bob", Username: "bob", Role: "user", LoggedIn: true}
	skill, err := svc.CreateSkill(alice, CreateSkillInput{Name: "私存技能", Purpose: "测试", UsageGuide: "测试说明", PromptTemplate: "秘密提示词", Visibility: VisibilityLocal})
	if err != nil {
		t.Fatal(err)
	}
	room := func(string, string, []CanvasImportNode, []CanvasImportEdge) error {
		t.Fatal("不应写旧协作房间")
		return nil
	}
	for _, recordOnly := range []bool{true, false} {
		_, err := svc.ImportSkillToCanvas(bob, CanvasImportRequest{SkillID: skill.ID, RecordOnly: recordOnly}, room)
		if err == nil || !strings.Contains(err.Error(), "无权访问") {
			t.Fatalf("recordOnly=%v：别人的私存技能应当被拒绝，得到 %v", recordOnly, err)
		}
	}
	res, err := svc.ImportSkillToCanvas(alice, CanvasImportRequest{SkillID: skill.ID, RecordOnly: true}, room)
	if err != nil {
		t.Fatal(err)
	}
	if res.ImportsCount != 1 || len(res.Nodes) != 0 || res.ImportedToRoom || res.SyncedToYingce {
		t.Fatalf("结果不对：%+v", res)
	}
}
