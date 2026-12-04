package v3

import (
	"encoding/json"
	"testing"

	"github.com/bsm/openrtb/v3"
	"github.com/stretchr/testify/require"

	"github.com/geniusrabbit/udetect"
)

func TestSUAFromDetectedDevice(t *testing.T) {
	d := &udetect.Device{
		DeviceType: udetect.DeviceTypePhone,
		Model:      "Pixel 8",
		OS:         &udetect.OS{Name: "Android", Version: "14"},
		Browser:    &udetect.Browser{Name: "Chrome", Version: "131.0.6778.86"},
	}
	sua := uopenrtbOpenrtbV3SUAFrom(d)
	require.Equal(t, &openrtb.UserAgent{
		Browsers: []openrtb.BrandVersion{{Brand: "Chrome", Version: []string{"131", "0", "6778", "86"}}},
		Platform: openrtb.BrandVersion{Brand: "Android", Version: []string{"14"}},
		Mobile:   1,
		Model:    "Pixel 8",
		Source:   3,
	}, sua)

	// The device carries it, and it serialises as OpenRTB 2.6 device.sua
	dev := uopenrtbOpenrtbV3DeviceFrom(d, &udetect.GeoDefault)
	raw, err := json.Marshal(dev)
	require.NoError(t, err)
	require.Contains(t, string(raw), `"sua":{"browsers":[{"brand":"Chrome","version":["131","0","6778","86"]}],"platform":{"brand":"Android","version":["14"]},"mobile":1,"model":"Pixel 8","source":3}`)
}

func TestSUATabletAndDesktopAreNotMobile(t *testing.T) {
	for _, dt := range []udetect.DeviceType{udetect.DeviceTypeTablet, udetect.DeviceTypePC} {
		sua := uopenrtbOpenrtbV3SUAFrom(&udetect.Device{DeviceType: dt, OS: &udetect.OS{Name: "Windows", Version: "10.0"}})
		require.NotNil(t, sua)
		require.Zero(t, sua.Mobile, dt)
		require.Empty(t, sua.Browsers)
		require.Equal(t, []string{"10", "0"}, sua.Platform.Version)
	}
}

func TestSUAOmittedWhenNothingIsKnown(t *testing.T) {
	require.Nil(t, uopenrtbOpenrtbV3SUAFrom(nil))
	require.Nil(t, uopenrtbOpenrtbV3SUAFrom(&udetect.Device{DeviceType: udetect.DeviceTypePhone, Model: "X"}))
	require.Nil(t, uopenrtbOpenrtbV3SUAFrom(&udetect.Device{OS: &udetect.OS{}, Browser: &udetect.Browser{}}))
	require.Nil(t, versionParts(""))
	require.Nil(t, versionParts("1..2"))
}
