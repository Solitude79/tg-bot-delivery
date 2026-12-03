package pricing

import "testing"

func TestPrice(t *testing.T) {
	cases := map[Category]int64{
		S:  15000,
		M:  25000,
		L:  50000,
		XL: 70000,
	}
	for cat, want := range cases {
		got, ok := Price(cat)
		if !ok {
			t.Errorf("Price(%q): not found", cat)
			continue
		}
		if got != want {
			t.Errorf("Price(%q) = %d, want %d", cat, got, want)
		}
	}

	if _, ok := Price(Category("XXL")); ok {
		t.Error("Price(XXL): expected not found")
	}
}

func TestCategoryFor(t *testing.T) {
	cases := []struct {
		name string
		dims Dimensions
		want Category
		ok   bool
	}{
		{"small", Dimensions{20, 10, 5, 500}, S, true},
		{"backpack", Dimensions{40, 30, 20, 3000}, M, true},
		{"microwave", Dimensions{55, 45, 35, 12000}, L, true},
		{"table", Dimensions{100, 70, 50, 25000}, XL, true},
		{"axis order does not matter", Dimensions{60, 20, 15, 1000}, L, true},
		{"too big", Dimensions{130, 80, 60, 10000}, "", false},
		{"too heavy", Dimensions{20, 10, 5, 35000}, "", false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := CategoryFor(tc.dims)
			if ok != tc.ok {
				t.Fatalf("CategoryFor(%v) ok = %v, want %v", tc.dims, ok, tc.ok)
			}
			if got != tc.want {
				t.Errorf("CategoryFor(%v) = %q, want %q", tc.dims, got, tc.want)
			}
		})
	}
}

func TestAllCategories(t *testing.T) {
	all := All()
	if len(all) != 4 {
		t.Fatalf("All() returned %d categories, want 4", len(all))
	}
	if all[0].Code != S || all[3].Code != XL {
		t.Errorf("All() order = %q..%q, want S..XL", all[0].Code, all[3].Code)
	}
}
