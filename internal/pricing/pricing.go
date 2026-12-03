package pricing

import "sort"

// Category — тарифная категория посылки.
type Category string

const (
	S  Category = "S"
	M  Category = "M"
	L  Category = "L"
	XL Category = "XL"
)

// MaxWeightG — общий лимит веса. Тяжелее — цена индивидуальная.
const MaxWeightG = 30000

// Dimensions — габариты посылки в сантиметрах и вес в граммах.
type Dimensions struct {
	Length  int
	Width   int
	Height  int
	WeightG int
}

// CategoryInfo описывает тарифную категорию.
type CategoryInfo struct {
	Code         Category
	Title        string
	MaxLength    int
	MaxWidth     int
	MaxHeight    int
	PriceKopecks int64
	Examples     string
}

var categories = []CategoryInfo{
	{Code: S, Title: "базовая", MaxLength: 30, MaxWidth: 20, MaxHeight: 15, PriceKopecks: 15000, Examples: "телефон, книга, косметика"},
	{Code: M, Title: "размером с рюкзак", MaxLength: 45, MaxWidth: 30, MaxHeight: 25, PriceKopecks: 25000, Examples: "рюкзак, кроссовки, куртка"},
	{Code: L, Title: "размером с микроволновку", MaxLength: 60, MaxWidth: 50, MaxHeight: 40, PriceKopecks: 50000, Examples: "микроволновка, большая коробка"},
	{Code: XL, Title: "размером со стол/стеллаж", MaxLength: 120, MaxWidth: 80, MaxHeight: 60, PriceKopecks: 70000, Examples: "стол, стеллаж, крупная техника"},
}

// All возвращает категории в порядке возрастания.
func All() []CategoryInfo {
	out := make([]CategoryInfo, len(categories))
	copy(out, categories)
	return out
}

// Price возвращает цену категории в копейках.
func Price(cat Category) (int64, bool) {
	for _, c := range categories {
		if c.Code == cat {
			return c.PriceKopecks, true
		}
	}
	return 0, false
}

// CategoryFor подбирает минимальную подходящую категорию по габаритам.
// false означает, что посылка крупнее XL или тяжелее лимита.
func CategoryFor(d Dimensions) (Category, bool) {
	if d.WeightG > MaxWeightG {
		return "", false
	}

	dims := sortedDesc(d.Length, d.Width, d.Height)
	for _, c := range categories {
		limits := sortedDesc(c.MaxLength, c.MaxWidth, c.MaxHeight)
		if dims[0] <= limits[0] && dims[1] <= limits[1] && dims[2] <= limits[2] {
			return c.Code, true
		}
	}
	return "", false
}

func sortedDesc(a, b, c int) [3]int {
	v := []int{a, b, c}
	sort.Sort(sort.Reverse(sort.IntSlice(v)))
	return [3]int{v[0], v[1], v[2]}
}
