package returns

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/proshop-app/proshop-marketplace/internal/domain/returns"
	"github.com/proshop-app/proshop-marketplace/pkg/ids"
)

func TestLegacyReturnSubmissionCanonicalForm(t *testing.T) {
	const legacy = `{"groups":[{"tenantId":"t1","items":[{"itemId":"p1","quantity":1}]}],` +
		`"pickupPoint":{"id":"pv1","address":"Точка"},"reason":"defect","comment":"Комментарий"}`
	var input Submission
	if err := json.Unmarshal([]byte(legacy), &input); err != nil {
		t.Fatal(err)
	}
	if got := canonicalSubmission(t, input); got != legacy {
		t.Fatalf("изменён вход старого digest: %s", got)
	}
}

func TestReturnSubmissionRoutesPickupByGroup(t *testing.T) {
	a := returns.PickupPoint{ID: "same-id", Address: "Первый адрес", Carrier: "cdek"}
	b := returns.PickupPoint{ID: "same-id", Address: "Второй адрес", Carrier: "yandex"}
	groups := []Selection{
		{TenantID: "t2", Items: []returns.Item{{ItemID: "p2", Quantity: 1}}, PickupPoint: &b},
		{TenantID: "t1", Items: []returns.Item{{ItemID: "p1", Quantity: 1}}, PickupPoint: &a},
	}
	input := Submission{Groups: groups, Reason: "defect"}
	digestInput := canonicalSubmission(t, input)
	input.Groups = []Selection{groups[1], groups[0]}
	if canonicalSubmission(t, input) != digestInput {
		t.Fatal("digest зависит от порядка групп")
	}
	if err := input.normalize(); err != nil {
		t.Fatal(err)
	}
	addresses := []returns.Address{{TenantID: "t2"}, {TenantID: "t1"}}
	const id ids.UUID = "00000000-0000-4000-8000-000000000001"
	commands := makeCommands(id, id, id, addresses, input)
	if *commands[0].body.PickupPoint != b || *commands[1].body.PickupPoint != a {
		t.Fatalf("перепутаны пункты разных групп: %+v", commands)
	}

	changed := a
	changed.Carrier = "yandex"
	input.Groups[0].PickupPoint = &changed
	if canonicalSubmission(t, input) == digestInput {
		t.Fatal("смена перевозчика должна менять digest")
	}
}

func TestReturnSubmissionRejectsIncompleteOrMixedPickup(t *testing.T) {
	const prefix = `{"reason":"defect","groups":[{"tenantId":"t1","items":[{"itemId":"p1","quantity":1}]`
	for _, suffix := range []string{
		`}]}`,
		`,"pickupPoint":{"id":"pv1","address":"Точка"}}]}`,
		`,"pickupPoint":{"id":"pv1","address":"Точка","carrier":"cdek"}}],` +
			`"pickupPoint":{"id":"pv2","address":"Другая точка"}}`,
	} {
		var input Submission
		if err := json.Unmarshal([]byte(prefix+suffix), &input); err != nil {
			t.Fatal(err)
		}
		if err := input.normalize(); !errors.Is(err, returns.ErrInput) {
			t.Fatalf("ожидался отказ для %s, получено %v", suffix, err)
		}
	}
}

func canonicalSubmission(t *testing.T, input Submission) string {
	t.Helper()
	if err := input.normalize(); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}
