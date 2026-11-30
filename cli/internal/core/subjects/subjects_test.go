package subjects

import "testing"

func TestLiveSubjects(t *testing.T) {
	tests := []struct {
		name string
		got  string
		want string
	}{
		{name: "user event", got: LiveSyncUserEvent("U1", "settings_updated"), want: "live.sync.user.U1.settings_updated"},
		{name: "room event", got: LiveSyncRoomEvent("channel", "R1", "typing"), want: "live.sync.room.channel.R1.typing"},
	}
	for _, test := range tests {
		if test.got != test.want {
			t.Errorf("%s = %q, want %q", test.name, test.got, test.want)
		}
	}
}
