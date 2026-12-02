package gcloud

import "testing"

func TestSplitStringIsDeterministic(t *testing.T) {
	split := map[string]int{"b-rev": 30, "a-rev": 70}
	for i := 0; i < 5; i++ {
		if got := SplitString(split); got != "a-rev=70,b-rev=30" {
			t.Fatalf("SplitString = %q", got)
		}
	}
	if got := SplitString(map[string]int{"only": 100}); got != "only=100" {
		t.Fatalf("single = %q", got)
	}
}

func TestMaxScaleInt(t *testing.T) {
	var s Service
	if n := maxScaleInt(s); n != 0 {
		t.Fatalf("unset maxScale should be 0, got %d", n)
	}
	s.Spec.Template.Metadata.Annotations = map[string]string{"autoscaling.knative.dev/maxScale": "12"}
	if n := maxScaleInt(s); n != 12 {
		t.Fatalf("maxScale = %d", n)
	}
	s.Spec.Template.Metadata.Annotations["autoscaling.knative.dev/maxScale"] = "auto"
	if n := maxScaleInt(s); n != 0 {
		t.Fatalf("non-numeric maxScale should be 0, got %d", n)
	}
}

func TestTrafficSplitPreview(t *testing.T) {
	c := Client{Project: "demo", Impersonate: ""}
	got := c.TrafficSplitPreview("api", "asia-northeast3", map[string]int{"new": 10, "old": 90})
	want := "gcloud run services update-traffic api --region asia-northeast3 --to-revisions new=10,old=90 --project demo"
	if got != want {
		t.Fatalf("preview mismatch:\n got: %s\nwant: %s", got, want)
	}
}
