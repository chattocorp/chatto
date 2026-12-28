package connectapi

import (
	"fmt"
	"strings"
	"testing"

	"connectrpc.com/connect"
	adminv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/admin/v1"
	apiv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/api/v1"
	"github.com/stretchr/testify/require"
)

func TestDisplayNamesAcrossAccountAPIs(t *testing.T) {
	env := newConnectAPITestEnv(t)
	operator := &adminUserManagementService{api: env.api}
	bots := &botService{api: env.api}
	ctx := withCaller(env.ctx, env.viewer)
	for i, name := range []string{"[DEV] ChattoBot", "🕹️", "👩‍💻", "「王小明」", "!!!", "Alice  Smith", "می\u200Cروم", "#️⃣"} {
		t.Run(name, func(t *testing.T) {
			human, err := operator.CreateUser(systemKeyContext(env.ctx, "migration"), connect.NewRequest(&adminv1.CreateUserRequest{
				Login: fmt.Sprintf("display-human-%d", i), DisplayName: "  " + name + "  ",
			}))
			require.NoError(t, err)
			require.Equal(t, name, human.Msg.GetMember().GetUser().GetDisplayName())
			allowBotCreation(t, env.ctx, env.core, env.viewer.Id)
			bot, err := bots.CreateBot(ctx, connect.NewRequest(&apiv1.CreateBotRequest{
				Login: fmt.Sprintf("display-bot-%d", i), DisplayName: "  " + name + "  ",
			}))
			require.NoError(t, err)
			require.Equal(t, name, bot.Msg.GetBot().GetUser().GetDisplayName())
			for _, id := range []string{human.Msg.GetMember().GetUser().GetId(), bot.Msg.GetBot().GetUser().GetId()} {
				account, err := env.core.GetUser(env.ctx, id)
				require.NoError(t, err)
				updated, err := env.users.UpdateUserProfile(withCaller(env.ctx, account), connect.NewRequest(&apiv1.UpdateUserProfileRequest{
					UserId: id, DisplayName: new(name + "!"),
				}))
				require.NoError(t, err)
				require.Equal(t, name+"!", updated.Msg.GetUser().GetDisplayName())
			}
		})
	}
	for _, name := range []string{"Bad\nName", "Bad\u2028Name", "Bad\u202EName", "Bad\u200BName", "\u0301", "\u200D", "\u3164", "\u2800", strings.Repeat("田", 33)} {
		t.Run("reject "+name, func(t *testing.T) {
			_, err := operator.CreateUser(systemKeyContext(env.ctx, "migration"), connect.NewRequest(&adminv1.CreateUserRequest{
				Login: "invalid-display-human", DisplayName: name,
			}))
			requireConnectCode(t, err, connect.CodeInvalidArgument)
			_, err = bots.CreateBot(ctx, connect.NewRequest(&apiv1.CreateBotRequest{
				Login: "invalid-display-bot", DisplayName: name,
			}))
			requireConnectCode(t, err, connect.CodeInvalidArgument)
			_, err = env.users.UpdateUserProfile(ctx, connect.NewRequest(&apiv1.UpdateUserProfileRequest{
				UserId: env.viewer.Id, DisplayName: new(name),
			}))
			requireConnectCode(t, err, connect.CodeInvalidArgument)
		})
	}
}
