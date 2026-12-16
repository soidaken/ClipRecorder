package main

import (
	"cliprecorder/internal/recording"

	"golang.org/x/sys/windows/registry"
)

// shotStyle is how a confirmed shot is framed on the clipboard.
type shotStyle int

const (
	styleRaw       shotStyle = iota // the pixels as captured
	styleLightCard                  // rounded corners, soft shadow
	styleDarkCard                   // rounded corners, dark outline
)

// prefs are the defaults the toolbars start from. A change made in a toolbar
// is written back at once, so the next capture starts where the last ended
// and the settings window always shows what the toolbars will use.
type prefs struct {
	ShotSaveFile bool
	ShotQuality  shotQuality
	ShotStyle    shotStyle
	ShotCopyPath bool

	RecordFPS         int
	RecordQuality     recording.Quality
	RecordSystemAudio bool
	RecordMicrophone  bool
	RecordEncoding    recording.EncodingMode
	RecordGIF         bool
}

const (
	prefShotSaveFile      = "ShotSaveFile"
	prefShotQuality       = "ShotQuality"
	prefShotStyle         = "ShotStyle"
	prefShotCopyPath      = "ShotCopyPath"
	prefRecordFPS         = "RecordFPS"
	prefRecordQuality     = "RecordQuality"
	prefRecordSystemAudio = "RecordSystemAudio"
	prefRecordMicrophone  = "RecordMicrophone"
	prefRecordEncoding    = "RecordEncoding"
	prefRecordGIF         = "RecordGIF"
)

func defaultPrefs() prefs {
	d := recording.DefaultOptions()
	return prefs{
		ShotSaveFile: true, ShotQuality: qualityMedium, ShotStyle: styleRaw,
		RecordFPS: d.FPS, RecordQuality: d.Quality, RecordSystemAudio: d.SystemAudio, RecordMicrophone: d.Microphone,
		RecordEncoding: recording.EncodingAuto,
	}
}

// prefStore reads and writes the preferences; tests swap it for memory.
var prefStore interface {
	int(name string) (int, bool)
	setInt(name string, value int)
} = registryPrefs{}

type registryPrefs struct{}

func (registryPrefs) int(name string) (int, bool) {
	key, err := registry.OpenKey(registry.CURRENT_USER, settingsKey, registry.QUERY_VALUE)
	if err != nil {
		return 0, false
	}
	defer key.Close()
	value, _, err := key.GetIntegerValue(name)
	return int(value), err == nil
}

func (registryPrefs) setInt(name string, value int) {
	key, _, err := registry.CreateKey(registry.CURRENT_USER, settingsKey, registry.SET_VALUE)
	if err != nil {
		return
	}
	defer key.Close()
	_ = key.SetDWordValue(name, uint32(value))
}

func loadPrefs() prefs {
	p := defaultPrefs()
	readBool := func(name string, target *bool) {
		if v, ok := prefStore.int(name); ok {
			*target = v != 0
		}
	}
	readInt := func(name string, low, high int, set func(int)) {
		if v, ok := prefStore.int(name); ok && v >= low && v <= high {
			set(v)
		}
	}
	readBool(prefShotSaveFile, &p.ShotSaveFile)
	readInt(prefShotQuality, int(qualityLow), int(qualityHigh), func(v int) { p.ShotQuality = shotQuality(v) })
	readInt(prefShotStyle, int(styleRaw), int(styleDarkCard), func(v int) { p.ShotStyle = shotStyle(v) })
	readBool(prefShotCopyPath, &p.ShotCopyPath)
	readInt(prefRecordFPS, 30, 60, func(v int) {
		if v == 30 || v == 60 {
			p.RecordFPS = v
		}
	})
	readInt(prefRecordQuality, int(recording.QualityStandard), int(recording.QualityUltra), func(v int) { p.RecordQuality = recording.Quality(v) })
	readBool(prefRecordSystemAudio, &p.RecordSystemAudio)
	readBool(prefRecordMicrophone, &p.RecordMicrophone)
	readInt(prefRecordEncoding, int(recording.EncodingAuto), int(recording.EncodingSoftware), func(v int) { p.RecordEncoding = recording.EncodingMode(v) })
	readBool(prefRecordGIF, &p.RecordGIF)
	return p
}

// save writes the values that differ from old, so a toolbar toggling one
// option does not rewrite the whole key.
func (p prefs) save(old prefs) {
	b := func(v bool) int {
		if v {
			return 1
		}
		return 0
	}
	writes := []struct {
		name     string
		now, was int
	}{
		{prefShotSaveFile, b(p.ShotSaveFile), b(old.ShotSaveFile)},
		{prefShotQuality, int(p.ShotQuality), int(old.ShotQuality)},
		{prefShotStyle, int(p.ShotStyle), int(old.ShotStyle)},
		{prefShotCopyPath, b(p.ShotCopyPath), b(old.ShotCopyPath)},
		{prefRecordFPS, p.RecordFPS, old.RecordFPS},
		{prefRecordQuality, int(p.RecordQuality), int(old.RecordQuality)},
		{prefRecordSystemAudio, b(p.RecordSystemAudio), b(old.RecordSystemAudio)},
		{prefRecordMicrophone, b(p.RecordMicrophone), b(old.RecordMicrophone)},
		{prefRecordEncoding, int(p.RecordEncoding), int(old.RecordEncoding)},
		{prefRecordGIF, b(p.RecordGIF), b(old.RecordGIF)},
	}
	for _, w := range writes {
		if w.now != w.was {
			prefStore.setInt(w.name, w.now)
		}
	}
}

// recordOptions is what a new recording starts with.
func (p prefs) recordOptions() recording.Options {
	return recording.Options{FPS: p.RecordFPS, SystemAudio: p.RecordSystemAudio, Microphone: p.RecordMicrophone,
		Quality: p.RecordQuality, Encoding: p.RecordEncoding}
}
