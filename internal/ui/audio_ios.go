//go:build ios

package ui

import (
	"log"
	"sync"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

var audioOnce sync.Once

// playbackAudio makes the app's sound a player's, once: it plays with the
// side switch on silent and goes on with the screen locked or the app in
// the background (UIBackgroundModes audio). Without it iOS gives an app
// the ambient session, which both silence.
func playbackAudio() {
	audioOnce.Do(func() {
		if _, err := purego.Dlopen("/System/Library/Frameworks/AVFAudio.framework/AVFAudio", purego.RTLD_NOW|purego.RTLD_GLOBAL); err != nil {
			log.Printf("audio: %v", err)
			return
		}
		// The values of AVAudioSessionCategoryPlayback and
		// AVAudioSessionModeMoviePlayback are their names.
		str := func(s string) objc.ID {
			return objc.ID(objc.GetClass("NSString")).Send(objc.RegisterName("stringWithUTF8String:"), s+"\x00")
		}
		s := objc.ID(objc.GetClass("AVAudioSession")).Send(objc.RegisterName("sharedInstance"))
		if !objc.Send[bool](s, objc.RegisterName("setCategory:mode:options:error:"), str("AVAudioSessionCategoryPlayback"), str("AVAudioSessionModeMoviePlayback"), uint(0), uintptr(0)) {
			log.Printf("audio: the session took no playback category")
		}
		if !objc.Send[bool](s, objc.RegisterName("setActive:error:"), true, uintptr(0)) {
			log.Printf("audio: the session did not activate")
		}
	})
}
