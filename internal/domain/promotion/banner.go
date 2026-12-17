package promotion

import (
	"fmt"
	"regexp"
)

// Места баннеров магазина: первый экран главной, лента главной, страница категории.
const (
	HomeTopBanner  = "home_top_banner"
	HomeFeedBanner = "home_feed_banner"
	CategoryBanner = "category_banner"
)

// bannerKey — ключ готовой картинки. Её размер измеряет и вписывает в имя сервер магазина,
// поэтому точность размера проверяется без чтения файла.
var bannerKey = regexp.MustCompile(
	`^[^/\\\s]+/marketplace/banner-([1-9][0-9]*x[1-9][0-9]*)-[0-9a-f-]{36}\|[0-9]+\.webp$`,
)

// BannerSize — точный размер картинки в пикселях.
type BannerSize struct {
	Width  int `json:"width"`
	Height int `json:"height"`
}

// BannerTemplate — картинки, без которых баннер не принимается: для компьютера и для телефона.
type BannerTemplate struct {
	Desktop BannerSize `json:"desktop"`
	Phone   BannerSize `json:"phone"`
}

// Creative — ключи готовых картинок баннера. После отправки заявки не меняются: покупатель
// видит ровно то, что одобрил оператор.
type Creative struct {
	Desktop string `json:"desktop"`
	Phone   string `json:"phone"`
}

// bannerTemplate один на все места: нарисованный баннер подходит любому из них.
var bannerTemplate = BannerTemplate{
	Desktop: BannerSize{Width: 2880, Height: 576},
	Phone:   BannerSize{Width: 1170, Height: 450},
}

// HomeBanners перечисляет места баннеров главной в порядке показа.
func HomeBanners() []string { return []string{HomeTopBanner, HomeFeedBanner} }

// IsBanner отличает места, где показывается нарисованный магазином баннер.
func IsBanner(code string) bool {
	return code == HomeTopBanner || code == HomeFeedBanner || code == CategoryBanner
}

// TemplateOf возвращает размеры баннера места; у остальных мест картинки нет.
func TemplateOf(code string) *BannerTemplate {
	if !IsBanner(code) {
		return nil
	}
	template := bannerTemplate
	return &template
}

// KindOf определяет вид размещения по месту.
func KindOf(code string) Kind {
	if IsBanner(code) {
		return Banner
	}
	return SponsoredSlot
}

// Validate принимает только картинки точного размера; месту без баннера картинка не положена.
func (c Creative) Validate(code string) error {
	template := TemplateOf(code)
	if template == nil {
		if c != (Creative{}) {
			return ErrInvalid
		}
		return nil
	}
	if template.Desktop.fits(c.Desktop) && template.Phone.fits(c.Phone) {
		return nil
	}
	return ErrCreativeSize.WithMessage(fmt.Sprintf(
		"Баннер принимается только в точных размерах: %s для компьютера и %s для телефона",
		template.Desktop,
		template.Phone,
	))
}

// String записывает размер так, как он входит в имя файла.
func (s BannerSize) String() string { return fmt.Sprintf("%dx%d", s.Width, s.Height) }

func (s BannerSize) fits(key string) bool {
	match := bannerKey.FindStringSubmatch(key)
	return match != nil && match[1] == s.String()
}

// PickBanners выбирает по одному баннеру на каждое место в заданном порядке. Магазин, уже
// показанный выше, уступает следующее место другим; единственный покупатель получает оба.
func PickBanners(candidates []CampaignState, places []string, random Random) []CampaignState {
	result := make([]CampaignState, 0, len(places))
	for _, place := range places {
		others, rest := []CampaignState{}, []CampaignState{}
		for _, candidate := range candidates {
			switch {
			case candidate.Status != Active || candidate.PlacementCode != place:
			case shownAbove(candidate, result):
				rest = append(rest, candidate)
			default:
				others = append(others, candidate)
			}
		}
		if len(others) == 0 {
			others = rest
		}
		if len(others) > 0 {
			result = append(result, others[random.IntN(len(others))])
		}
	}
	return result
}

func shownAbove(candidate CampaignState, shown []CampaignState) bool {
	for _, campaign := range shown {
		if campaign.TenantID == candidate.TenantID {
			return true
		}
	}
	return false
}
