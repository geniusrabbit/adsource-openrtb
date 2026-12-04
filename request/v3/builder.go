package v3

import (
	"encoding/json"
	"strings"

	openrtbnreq "github.com/bsm/openrtb/native/request"
	"github.com/bsm/openrtb/v3"

	"github.com/geniusrabbit/adcorelib/admodels/types"
	"github.com/geniusrabbit/adcorelib/adtype"
	"github.com/geniusrabbit/udetect"

	requestoptions "github.com/geniusrabbit/adsource-openrtb/request/options"
	"github.com/geniusrabbit/adsource-openrtb/request/rtbrules"
)

type formatChecker func(format *types.Format, intr bool) bool

// Builder constructs OpenRTB v3 bid requests.
type Builder struct {
	checker formatChecker
	rules   rtbrules.RTBRuler
}

// New returns a new Builder.
func New(checker formatChecker, rules rtbrules.RTBRuler) *Builder {
	return &Builder{checker: checker, rules: rules}
}

// Build constructs an OpenRTB v3 bid request and returns it as requestoptions.RTBRequest.
func (b *Builder) Build(req adtype.BidRequester, opts ...requestoptions.BidRequestRTBOption) (requestoptions.RTBRequest, error) {
	return b.requestToRTBv3(req, opts...)
}

func (b *Builder) isAcceptableFormat(format *types.Format, imp *adtype.Impression) bool {
	if b.checker != nil && !b.checker(format, imp.IsInterstitial()) {
		return false
	}
	if b.rules != nil {
		if imp.IsPush() && !b.rules.IsPushSupport(format) {
			return false
		}
		if imp.IsInterstitial() && !b.rules.IsInterstitialSupport(format) {
			return false
		}
		if !b.rules.IsFormatSupport(format) {
			return false
		}
	}
	return true
}

func (b *Builder) requestToRTBv3(req adtype.BidRequester, opts ...requestoptions.BidRequestRTBOption) (*openrtb.BidRequest, error) {
	var opt requestoptions.BidRequestRTBOptions
	for _, fn := range opts {
		fn(&opt)
	}
	bidReq := &openrtb.BidRequest{
		ID:                req.ID(),
		Impressions:       b.openrtbV3Impressions(req, &opt),
		Site:              uopenrtbOpenrtbV3SiteFrom(req.SiteInfo()),
		App:               uopenrtbOpenrtbV3ApplicationFrom(req.AppInfo()),
		Device:            uopenrtbOpenrtbV3DeviceFrom(req.DeviceInfo(), req.UserInfo().Geo),
		User:              uopenrtbOpenrtbV3UserInfo(req.UserInfo()),
		AuctionType:       int(opt.AuctionType),            // 1 = First Price, 2 = Second Price Plus
		TimeMax:           int(opt.TimeMax.Milliseconds()), // Maximum amount of time in milliseconds to submit a bid
		Seats:             nil,                             // Array of buyer seats allowed to bid on this auction
		AllImpressions:    0,                               //
		Currencies:        opt.Currencies(),                // Array of allowed currencies
		BlockedCategories: nil,                             // Blocked Advertiser Categories
		BlockedAdvDomains: nil,                             // Array of strings of blocked toplevel domains of advertisers
		Regulations:       nil,
		Ext:               nil,
	}
	if err := bidReq.Validate(); err != nil {
		return nil, err
	}
	return bidReq, nil
}

func (b *Builder) openrtbV3Impressions(req adtype.BidRequester, opts *requestoptions.BidRequestRTBOptions) (list []openrtb.Impression) {
	for _, imp := range req.Impressions() {
		for _, format := range imp.Formats() {
			if b.isAcceptableFormat(format, imp) {
				if openRTBImp := b.openrtbV3ImpressionByFormat(req, imp, format, opts); openRTBImp != nil {
					list = append(list, *openRTBImp)
				}
			}
		}
	}
	return list
}

func (b *Builder) openrtbV3ImpressionByFormat(req adtype.BidRequester, imp *adtype.Impression, format *types.Format, opts *requestoptions.BidRequestRTBOptions) *openrtb.Impression {
	var (
		banner *openrtb.Banner
		video  *openrtb.Video
		native *openrtb.Native
		ext    json.RawMessage
	)

	if b.rules == nil || !b.rules.NoRequestObject(format, imp.IsInterstitial(), imp.IsPush()) {
		switch {
		case format.IsBanner() || format.IsProxy():
			banner = openrtbV3Banner(imp, format)
		case format.IsNative():
			native = &openrtb.Native{
				Request:      openrtbV3NativeRequest(req, imp, format, opts),
				Version:      opts.OpenNativeVer(),
				APIs:         nil,
				BlockedAttrs: nil,
				Ext:          nil,
			}
		case format.IsDirect():
		case format.IsVideo():
			video = openrtbV3Video(imp, format)
		default:
			return nil
		}
	}

	impObj := &openrtb.Impression{
		ID:                    imp.IDByFormat(format),
		Banner:                banner,
		Video:                 video,
		Native:                native,
		DisplayManager:        "",                                            // Name of ad mediation partner, SDK technology, etc
		DisplayManagerVersion: "",                                            // Version of the above
		Interstitial:          b2i(imp.IsInterstitial()),                     // Interstitial, Default: 0 ("1": Interstitial, "0": Something else)
		TagID:                 imp.Target.Codename(),                         // IDentifier for specific ad placement or ad tag
		BidFloor:              max(imp.BidFloorCPM.Float64(), opts.BidFloor), // Bid floor for this impression in CPM
		BidFloorCurrency:      "",                                            // Currency of bid floor
		Secure:                openrtb.NumberOrString(b2i(req.IsSecure())),   // Flag to indicate whether the impression requires secure HTTPS URL creative assets and markup.
		IFrameBusters:         nil,                                           // Array of names for supported iframe busters.
		PMP:                   nil,                                           // A reference to the PMP object containing any Deals eligible for the impression object.
		Ext:                   ext,
	}

	if b.rules != nil {
		if err := b.rules.AdjustImpression((*ImpressionWrapper)(impObj), imp, format); err != nil {
			return nil
		}
	}

	return impObj
}

func openrtbV3Banner(imp *adtype.Impression, format *types.Format) *openrtb.Banner {
	w, h := imp.Width, imp.Height
	wm, wh := imp.WidthMax, imp.HeightMax
	if w < 1 && h < 1 {
		w, h = format.Width, format.Height
	}
	if !format.IsStretch() {
		wm, wh = 0, 0
	}
	var btype []openrtb.BannerType
	if !imp.IsInterstitial() {
		if format.IsProxy() {
			// Blocked creative types for proxy formats (1 = XHTML Text Ad, 2 = XHTML Banner Ad)
			btype = []openrtb.BannerType{openrtb.BannerTypeXHTMLText, openrtb.BannerTypeXHTML}
		} else {
			// Blocked creative types for regular banner formats (3 = JavaScript Ad, 4 = Iframe Ad)
			btype = []openrtb.BannerType{openrtb.BannerTypeJS, openrtb.BannerTypeFrame}
		}
	} else {
		w, h, wm, wh = max(w, wm), max(h, wh), 0, 0
	}
	return &openrtb.Banner{
		ID:           "",
		Width:        max(w, 5),
		Height:       max(h, 5),
		WidthMax:     wm,
		HeightMax:    wh,
		WidthMin:     0,
		HeightMin:    0,
		Position:     openrtb.AdPosition(imp.Pos),
		BlockedTypes: btype,
		BlockedAttrs: nil,
		MIMEs:        nil,
		TopFrame:     0,
		ExpDirs:      nil,
		APIs:         nil,
		Ext:          nil,
	}
}

func openrtbV3Video(imp *adtype.Impression, _ *types.Format) *openrtb.Video {
	return &openrtb.Video{
		MIMEs:         []string{"video/mp4", "video/webm"},
		MinDuration:   0,
		MaxDuration:   0,
		Protocols:     nil,
		Width:         imp.Width,
		Height:        imp.Height,
		Position:      openrtb.AdPosition(imp.Pos),
		StartDelay:    0,
		Linearity:     0,
		Skip:          1,
		SkipMin:       0,
		SkipAfter:     3,
		BlockedAttrs:  nil,
		BoxingAllowed: &[]int{1}[0],
		MaxExtended:   0,
		Ext:           nil,
	}
}

func openrtbV3NativeRequest(req adtype.BidRequester, imp *adtype.Impression, format *types.Format, opts *requestoptions.BidRequestRTBOptions) json.RawMessage {
	native := &openrtbnreq.Request{
		Ver:              opts.OpenNativeVer(),                    // Version of the Native Markup
		LayoutID:         0,                                       // DEPRECATED The Layout ID of the native ad
		AdUnitID:         0,                                       // DEPRECATED The Ad unit ID of the native ad
		ContextTypeID:    imp.ContextType(),                       // The context in which the ad appears
		ContextSubTypeID: imp.ContextSubType(),                    // A more detailed context in which the ad appears
		PlacementTypeID:  imp.PlacementType(),                     // The design/format/layout of the ad unit being offered
		PlacementCount:   imp.Count,                               // The number of identical placements in this Layout
		Sequence:         0,                                       // 0 for the first ad, 1 for the second ad, and so on
		Assets:           openrtbV3NativeAssets(req, imp, format), // An array of Asset Objects
		Ext:              nil,
	}

	nativePrepared, _ := json.Marshal(native)
	nativePrepared, _ = json.Marshal(`{"native":` + string(nativePrepared) + `}`)

	return json.RawMessage(nativePrepared)
}

func openrtbV3NativeAssets(_ adtype.BidRequester, _ *adtype.Impression, format *types.Format) []openrtbnreq.Asset {
	assets := make([]openrtbnreq.Asset, 0, len(format.Config.Assets)+len(format.Config.Fields))
	for _, asset := range format.Config.Assets {
		if !asset.IsVideoSupport() || asset.IsImageSupport() {
			var typeid openrtbnreq.ImageTypeID
			switch asset.Name {
			case types.FormatAssetMain:
				typeid = openrtbnreq.ImageTypeMain
			case types.FormatAssetIcon:
				typeid = openrtbnreq.ImageTypeIcon
			case "logo":
				typeid = openrtbnreq.ImageTypeLogo
			}
			assets = append(assets, openrtbnreq.Asset{
				ID:       int(asset.ID),
				Required: b2i(asset.Required),
				Image: &openrtbnreq.Image{
					TypeID:    typeid,
					WidthMin:  asset.MinWidth,
					HeightMin: asset.MinHeight,
					Mimes:     asset.AllowedTypes,
				},
			})
		}
	}
	for _, field := range format.Config.Fields {
		if asset, ok := openrtbV3NativeFieldAsset(&field); ok {
			assets = append(assets, asset)
		}
	}
	return assets
}

func uopenrtbOpenrtbV3UserInfo(u *adtype.User) *openrtb.User {
	data := make([]openrtb.Data, 0, len(u.Data))
	for _, it := range u.Data {
		dataItem := openrtb.Data{Name: it.Name}
		for i := range it.Segment {
			dataItem.Segment = append(dataItem.Segment, openrtb.Segment{
				Name:  it.Segment[i].Name,
				Value: it.Segment[i].Value,
			})
		}
		data = append(data, dataItem)
	}
	return &openrtb.User{
		ID:          u.ID,       // Unique consumer ID of this user on the exchange
		BuyerID:     "",         // Buyer-specific ID for the user as mapped by the exchange for the buyer.
		BuyerUID:    "",         // Buyer-specific ID for the user as mapped by the exchange for the buyer.
		YearOfBirth: 0,          // Year of birth as a 4-digit integer.
		Gender:      u.Gender,   // Gender ("M": male, "F" female, "O" Other)
		Keywords:    u.Keywords, // Comma separated list of keywords, interests, or intent
		CustomData:  "",         // Optional feature to pass bidder data set in the exchange's cookie.
		Geo:         uopenrtbOpenrtbV3GeoFrom(u.Geo),
		Data:        data,
		Ext:         nil,
	}
}

func uopenrtbOpenrtbV3GeoFrom(g *udetect.Geo) *openrtb.Geo {
	return &openrtb.Geo{
		Latitude:      g.Lat,              // Latitude from -90 to 90
		Longitude:     g.Lon,              // Longitude from -180 to 180
		Type:          0,                  // Indicate the source of the geo data
		Accuracy:      0,                  // Estimated location accuracy in meters
		LastFix:       0,                  // Number of seconds since this geolocation fix was established.
		IPService:     0,                  // Service or provider used to determine geolocation from IP address
		Country:       g.Country.ISO2(),   // Country using ISO 3166-1 Alpha 2
		Region:        g.Region.ISO3166(), // Region using ISO 3166-2
		RegionFIPS104: g.RegionFIPS104,    // Region of a country using FIPS 10-4
		Metro:         g.Metro,            //
		City:          g.City,             //
		ZIP:           g.ZIP,              //
		UTCOffset:     g.UTCOffset,        // Local time as the number +/- of minutes from UTC
		Ext:           nil,                //
	}
}

func uopenrtbOpenrtbV3SiteFrom(s *udetect.Site) *openrtb.Site {
	if s == nil {
		return nil
	}
	codes := s.Content10Codes()
	cats := make([]openrtb.ContentCategory, 0, len(codes))
	for _, ct := range codes {
		cats = append(cats, openrtb.ContentCategory(ct))
	}
	return &openrtb.Site{
		ID:            s.ExtID,
		Keywords:      s.Keywords,
		Categories:    cats,
		Domain:        s.Domain,
		PrivacyPolicy: new(s.PrivacyPolicy),
		Page:          s.Page,
		Referrer:      s.Referrer,
		Search:        s.Search,
		Mobile:        s.Mobile,
	}
}

func uopenrtbOpenrtbV3ApplicationFrom(a *udetect.App) *openrtb.App {
	if a == nil {
		return nil
	}
	codes := a.Content10Codes()
	cats := make([]openrtb.ContentCategory, 0, len(codes))
	for _, ct := range codes {
		cats = append(cats, openrtb.ContentCategory(ct))
	}
	return &openrtb.App{
		ID:            a.ExtID,
		Keywords:      a.Keywords,
		Categories:    cats,
		PrivacyPolicy: new(a.PrivacyPolicy),
		Bundle:        a.Bundle,
		StoreURL:      a.StoreURL,
		Version:       a.Ver,
		Paid:          a.Paid,
	}
}

func uopenrtbOpenrtbV3DeviceType(dt udetect.DeviceType) openrtb.DeviceType {
	switch dt {
	case udetect.DeviceTypeMobile:
		return openrtb.DeviceTypeMobile
	case udetect.DeviceTypePC:
		return openrtb.DeviceTypePC
	case udetect.DeviceTypeTV:
		return openrtb.DeviceTypeTV
	case udetect.DeviceTypePhone:
		return openrtb.DeviceTypePhone
	case udetect.DeviceTypeTablet:
		return openrtb.DeviceTypeTablet
	case udetect.DeviceTypeConnected:
		return openrtb.DeviceTypeConnected
	case udetect.DeviceTypeSetTopBox:
		return openrtb.DeviceTypeSetTopBox
	case udetect.DeviceTypeWatch, udetect.DeviceTypeGlasses:
	}
	return openrtb.DeviceTypeUnknown
}

func uopenrtbOpenrtbV3DeviceFrom(d *udetect.Device, geo *udetect.Geo) *openrtb.Device {
	if d == nil {
		return nil
	}
	var (
		browser = d.Browser
		os      = d.OS
		carrier *udetect.Carrier
		ipV4    = geo.IPv4String()
	)
	if browser == nil {
		browser = &udetect.BrowserDefault
	}
	if os == nil {
		os = &udetect.OSDefault
	}
	if geo == nil {
		geo = &udetect.GeoDefault
	}
	if carrier = geo.Carrier; carrier == nil {
		carrier = &udetect.CarrierDefault
	}
	if ipV4 == "" && geo.IPv6String() == "" {
		ipV4 = "0.0.0.0"
	}
	return &openrtb.Device{
		UA:           browser.UA,
		Geo:          uopenrtbOpenrtbV3GeoFrom(geo),
		DNT:          int(browser.DNT),
		LMT:          int(browser.LMT),
		IP:           ipV4,
		IPv6:         geo.IPv6String(),
		DeviceType:   uopenrtbOpenrtbV3DeviceType(d.DeviceType),
		Make:         d.Make,
		Model:        d.Model,
		OS:           os.Name,
		OSVersion:    os.Version,
		HWVersion:    d.HwVer,
		Height:       d.Height,
		Width:        d.Width,
		PPI:          d.PPI,
		PixelRatio:   d.PxRatio,
		JS:           int(browser.JS),
		GeoFetch:     0,
		FlashVersion: browser.FlashVer,
		Language:     udetect.LanguageISO2(browser.PrimaryLanguage),
		Carrier:      carrier.Name,
		MCCMNC:       "",
		ConnType:     openrtb.ConnType(d.ConnType),
		IFA:          d.IFA,
		Sua:          uopenrtbOpenrtbV3SUAFrom(d),
		IDSHA1:       "",
		IDMD5:        "",
		PIDSHA1:      "",
		PIDMD5:       "",
		MacSHA1:      "",
		MacMD5:       "",
	}
}

// uaSourceParsed is AdCOM 1.0 "User-Agent Source" 3: parsed from the UA.
// The detected device mixes the UA with Client Hints when the request had
// them, so the conservative value is used.
const uaSourceParsed = 3

// uopenrtbOpenrtbV3SUAFrom builds the OpenRTB 2.6 structured user agent from
// the detected device: the browser and OS families with their versions, the
// model and the mobile flag. It returns nil when neither the browser nor the
// OS is known.
func uopenrtbOpenrtbV3SUAFrom(d *udetect.Device) *openrtb.UserAgent {
	if d == nil {
		return nil
	}
	var sua openrtb.UserAgent
	if b := d.Browser; b != nil && b.Name != "" {
		sua.Browsers = []openrtb.BrandVersion{{Brand: b.Name, Version: versionParts(b.Version)}}
	}
	if os := d.OS; os != nil && os.Name != "" {
		sua.Platform = openrtb.BrandVersion{Brand: os.Name, Version: versionParts(os.Version)}
	}
	if len(sua.Browsers) == 0 && sua.Platform.Brand == "" {
		return nil
	}
	switch d.DeviceType {
	case udetect.DeviceTypePhone, udetect.DeviceTypeMobile:
		// sua.mobile follows Sec-CH-UA-Mobile: phones prefer the mobile
		// version, tablets (as Chrome on a tablet) do not
		sua.Mobile = 1
	}
	sua.Model = d.Model
	sua.Source = uaSourceParsed
	return &sua
}

// versionParts splits "131.0.6778.86" into its components. Empty and
// non-version values give nil.
func versionParts(v string) []string {
	v = strings.TrimSpace(v)
	if v == "" {
		return nil
	}
	parts := strings.Split(v, ".")
	for _, p := range parts {
		if p == "" {
			return nil
		}
	}
	return parts
}

func openrtbV3NativeFieldAsset(field *types.FormatField) (openrtbnreq.Asset, bool) {
	switch field.Name {
	case types.FormatFieldTitle:
		return openrtbnreq.Asset{
			ID:       field.ID,
			Required: b2i(field.Required),
			Title:    &openrtbnreq.Title{Length: field.MaxLength()},
		}, true
	case types.FormatFieldDescription:
		return openrtbnreq.Asset{
			ID:       field.ID,
			Required: b2i(field.Required),
			Data:     &openrtbnreq.Data{TypeID: openrtbnreq.DataTypeDesc, Length: field.MaxLength()},
		}, true
	case types.FormatFieldBrandname:
		return openrtbnreq.Asset{
			ID:       field.ID,
			Required: b2i(field.Required),
			Data:     &openrtbnreq.Data{TypeID: openrtbnreq.DataTypeSponsored, Length: field.MaxLength()},
		}, true
	case types.FormatFieldPhone:
		return openrtbnreq.Asset{
			ID:       field.ID,
			Required: b2i(field.Required),
			Data:     &openrtbnreq.Data{TypeID: openrtbnreq.DataTypePhone, Length: field.MaxLength()},
		}, true
	case types.FormatFieldURL:
		return openrtbnreq.Asset{
			ID:       field.ID,
			Required: b2i(field.Required),
			Data:     &openrtbnreq.Data{TypeID: openrtbnreq.DataTypeDisplayURL, Length: field.MaxLength()},
		}, true
	case types.FormatFieldRating:
		return openrtbnreq.Asset{
			ID:       field.ID,
			Required: b2i(field.Required),
			Data:     &openrtbnreq.Data{TypeID: openrtbnreq.DataTypeRating, Length: field.MaxLength()},
		}, true
	case types.FormatFieldLikes:
		return openrtbnreq.Asset{
			ID:       field.ID,
			Required: b2i(field.Required),
			Data:     &openrtbnreq.Data{TypeID: openrtbnreq.DataTypeLikes, Length: field.MaxLength()},
		}, true
	case types.FormatFieldAddress:
		return openrtbnreq.Asset{
			ID:       field.ID,
			Required: b2i(field.Required),
			Data:     &openrtbnreq.Data{TypeID: openrtbnreq.DataTypeAddress, Length: field.MaxLength()},
		}, true
	case types.FormatFieldSponsored:
		return openrtbnreq.Asset{
			ID:       field.ID,
			Required: b2i(field.Required),
			Data:     &openrtbnreq.Data{TypeID: openrtbnreq.DataTypeSponsored, Length: field.MaxLength()},
		}, true
	}
	return openrtbnreq.Asset{}, false
}

//go:inline
func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}
