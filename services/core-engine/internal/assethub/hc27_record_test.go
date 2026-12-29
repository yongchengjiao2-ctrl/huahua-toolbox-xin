package assethub

import "testing"

// HC-27：花花画布自己放好素材后只记次数；不写旧协作房间，别人的私存素材记不了也读不到。
func TestHC27RecordOnlyImport(t *testing.T) {
	svc, err := NewService(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	alice := Actor{UserID: "alice", Username: "alice", Role: "user", LoggedIn: true}
	bob := Actor{UserID: "bob", Username: "bob", Role: "user", LoggedIn: true}
	asset, err := svc.CreateAssetFromUploads(alice, CreateAssetInput{Kind: KindVoice, Name: "私存声音", Visibility: VisibilityLocal}, []UploadedMediaFile{{Filename: "a.wav", MIMEType: "audio/wav", Data: generateStarterWAV("voice", 1)}})
	if err != nil {
		t.Fatal(err)
	}
	room := func(string, string, []CanvasImportNode, []CanvasImportEdge) error {
		t.Fatal("只记次数时不能写旧协作房间")
		return nil
	}
	if _, err := svc.ImportAssetToCanvas(bob, CanvasImportRequest{AssetID: asset.ID, RecordOnly: true}, room); err == nil {
		t.Fatal("别人的私存素材应当被拒绝")
	}
	res, err := svc.ImportAssetToCanvas(alice, CanvasImportRequest{AssetID: asset.ID, RecordOnly: true}, room)
	if err != nil {
		t.Fatal(err)
	}
	if res.ImportsCount != 1 || len(res.Nodes) != 0 || res.ImportedToRoom || res.SyncedToYingce {
		t.Fatalf("结果不对：%+v", res)
	}
}
