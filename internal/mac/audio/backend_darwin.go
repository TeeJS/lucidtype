//go:build darwin

package audio

import "github.com/gen2brain/malgo"

// backends is what miniaudio talks to on this OS (backend_linux.go has Linux's).
var backends = []malgo.Backend{malgo.BackendCoreaudio}

const backendName = "CoreAudio"
