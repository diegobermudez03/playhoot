// The content facts of a game version other parts of Play read: what the
// live Runtime must know to run it, and signed access to the frontend
// package and assets a player downloads.

package versions

import "time"

// RuntimeManifest is what the live Runtime must know about the game version
// a Session is pinned to. It never changes for a Session.
type RuntimeManifest struct {
	// MinPlayers and MaxPlayers bound how many players a game can start
	// with; 1 <= MinPlayers <= MaxPlayers.
	MinPlayers int
	MaxPlayers int

	// Inputs are the logical inputs SAMPLEs carry, in name order; none means
	// the game takes no SAMPLE.
	Inputs []RuntimeInput

	// Commands are the COMMANDs the game accepts, in name order.
	Commands []RuntimeCommand

	// Update means the game implements update(), which the Runtime calls
	// periodically while the game runs.
	Update bool

	// Rejoin means the game implements playerRejoined(), so a disconnected
	// participant may ask to come back.
	Rejoin bool

	// InputRequirements are the interactions the game uses and the devices
	// that can play it.
	InputRequirements RuntimeInputRequirements
}

// RuntimeInputRequirements are the interactions a game version uses: keyboard
// keys, moving the pointer without pressing (hover), and pressing or dragging.
// Devices is desktop, mobile or both: the device classes that can play it.
type RuntimeInputRequirements struct {
	Devices          string
	UsesKeyboard     bool
	UsesPointerHover bool
	UsesPointerPress bool
}

// RuntimeCommand is one declared COMMAND; its payload fields are declared
// like SAMPLE inputs, in name order.
type RuntimeCommand struct {
	Name    string
	Payload []RuntimeInput
}

// RuntimeInput is one declared SAMPLE input. Type is boolean, number,
// vector2, string or enum; Default is the value an omitted input takes, as
// JSON, already filled in when the manifest relies on the natural zero.
type RuntimeInput struct {
	Name     string
	Type     string
	Nullable bool
	Min      *float64
	Max      *float64
	Values   []string
	Default  []byte
}

// FrontendAccess is signed access to a game version's frontend package and
// its assets, all expiring at ExpiresAt, after the Session it was granted for
// ends. SHA256 is the package's content hash.
type FrontendAccess struct {
	URL       string
	SHA256    string
	ExpiresAt time.Time
	Viewport  Viewport

	// Assets are the version's assets the frontend may load; empty when it
	// has none.
	Assets []FrontendAsset
}

// FrontendAsset is signed access to one asset of a game version, by the
// logical key its frontend knows it as. Type is image, audio or video; SHA256
// and Size (bytes) describe its content.
type FrontendAsset struct {
	Key      string
	Type     string
	MIMEType string
	SHA256   string
	Size     int64
	URL      string
}

// Viewport is the fixed shape a game version's frontend is shown in: one of
// the aspect ratios Playhoot offers and its logical resolution, the size the
// frontend draws in and receives input in.
type Viewport struct {
	AspectRatio string
	Width       int
	Height      int
}
