package cmd

import (
	"errors"
	"fmt"
	"strings"

	adminv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/admin/v1"
	"github.com/chattocorp/chatto/cli/internal/pb/chatto/admin/v1/adminv1connect"
	apiv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/api/v1"
	"github.com/chattocorp/chatto/cli/internal/pb/chatto/api/v1/apiv1connect"
	"github.com/spf13/cobra"
)

var operatorRoomCmd = &cobra.Command{
	Use:   "room",
	Short: "Find and create channel rooms through the public API",
}

func init() {
	addAPICommand(operatorRoomCmd)
	operatorRoomCmd.AddCommand(operatorRoomListCmd())
	operatorRoomCmd.AddCommand(operatorRoomCreateCmd())
}

func operatorRoomCreateCmd() *cobra.Command {
	var name, description, groupID string
	cmd := &cobra.Command{
		Use:   "create",
		Short: "Create a channel room",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if strings.TrimSpace(name) == "" {
				return errors.New("--name is required")
			}
			client, err := apiClient(apiv1connect.NewRoomServiceClient)
			if err != nil {
				return err
			}
			resp, err := client.CreateRoom(cmd.Context(), operatorRequest(&apiv1.CreateRoomRequest{
				Name: name, Description: description, GroupId: groupID,
			}))
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			return printOperatorOutput(out, resp.Msg, func() {
				room := resp.Msg.GetRoom()
				fmt.Fprintf(out, "%s\t%s\tgroup=%s\tarchived=%t\tdescription=%q\n", room.GetId(), room.GetName(), room.GetGroupId(), room.GetArchived(), room.GetDescription())
			})
		},
	}
	cmd.Flags().StringVar(&name, "name", "", "channel name")
	cmd.Flags().StringVar(&description, "description", "", "channel description")
	cmd.Flags().StringVar(&groupID, "group-id", "", "room group ID (default: first group)")
	return cmd
}

func operatorRoomListCmd() *cobra.Command {
	var name string
	var limit int32
	var offset int32
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List channel rooms, including archived rooms",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if offset < 0 {
				return errors.New("--offset must be greater than or equal to 0")
			}
			requestLimit := min(max(limit, 0), 100)
			client, err := apiClient(adminv1connect.NewAdminRoomServiceClient)
			if err != nil {
				return err
			}
			resp, err := client.ListRooms(cmd.Context(), operatorRequest(&adminv1.ListRoomsRequest{
				Name: name,
				Page: &apiv1.PageRequest{Limit: requestLimit, Offset: offset},
			}))
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			return printOperatorOutput(out, resp.Msg, func() {
				for _, room := range resp.Msg.GetRooms() {
					fmt.Fprintf(out, "%s\t%s\tgroup=%s\tarchived=%t\tdescription=%q\n", room.GetId(), room.GetName(), room.GetGroupId(), room.GetArchived(), room.GetDescription())
				}
				page := resp.Msg.GetPage()
				fmt.Fprintf(out, "total=%d has_more=%t\n", page.GetTotalCount(), page.GetHasMore())
			})
		},
	}
	cmd.Flags().StringVar(&name, "name", "", "exact stored channel name")
	cmd.Flags().Int32Var(&limit, "limit", 20, "maximum rooms to return")
	cmd.Flags().Int32Var(&offset, "offset", 0, "zero-based result offset")
	return cmd
}
