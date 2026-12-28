package cmd

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/chattocorp/chatto/cli/internal/core"
	adminv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/admin/v1"
	"github.com/chattocorp/chatto/cli/internal/pb/chatto/admin/v1/adminv1connect"
	"github.com/spf13/cobra"
	"google.golang.org/protobuf/types/known/timestamppb"
)

var operatorMessageCmd = &cobra.Command{Use: "message", Short: "Manage historical messages"}

func init() {
	addAPICommand(operatorMessageCmd)
	operatorMessageCmd.AddCommand(operatorMessageImportCmd())
	operatorMessageCmd.AddCommand(operatorReactionImportCmd())
}

func operatorMessageImportCmd() *cobra.Command {
	var roomID, authorID, createdAt, editedAt, inReplyTo, body, bodyFile string
	var previewURL, previewTitle, previewDescription, previewType string
	var bodyStdin bool
	var threadRootID string
	var idempotencyKey string
	var createThread bool
	var deleted bool
	var assetIDs []string
	cmd := &cobra.Command{
		Use: "import", Short: "Import one historical channel message", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if strings.TrimSpace(roomID) == "" || strings.TrimSpace(authorID) == "" || createdAt == "" {
				return errors.New("--room-id, --author-id, and --created-at are required")
			}
			bodySources := 0
			for _, selected := range []bool{cmd.Flags().Changed("body"), cmd.Flags().Changed("body-file"), bodyStdin} {
				if selected {
					bodySources++
				}
			}
			if bodySources > 1 {
				return errors.New("use only one of --body, --body-file, or --body-stdin")
			}
			if cmd.Flags().Changed("body-file") && strings.TrimSpace(bodyFile) == "" {
				return errors.New("--body-file needs a path")
			}
			if bodyFile != "" {
				file, err := os.Open(bodyFile)
				if err != nil {
					return err
				}
				defer file.Close()
				info, err := file.Stat()
				if err != nil {
					return err
				}
				if !info.Mode().IsRegular() {
					return errors.New("--body-file must be a regular file")
				}
				bodyBytes, err := io.ReadAll(io.LimitReader(file, int64(core.MaxMessageBodyLength)+1))
				if err != nil {
					return err
				}
				body = string(bodyBytes)
			}
			if bodyStdin {
				bodyBytes, err := io.ReadAll(io.LimitReader(cmd.InOrStdin(), int64(core.MaxMessageBodyLength)+1))
				if err != nil {
					return err
				}
				body = string(bodyBytes)
			}
			if len(body) > core.MaxMessageBodyLength {
				return fmt.Errorf("message body exceeds %d bytes", core.MaxMessageBodyLength)
			}
			created, err := time.Parse(time.RFC3339Nano, createdAt)
			if err != nil {
				return fmt.Errorf("--created-at: %w", err)
			}
			message := &adminv1.HistoricalMessage{AuthorId: authorID, CreatedAt: timestamppb.New(created), Body: body, Deleted: deleted}
			if previewURL != "" || previewTitle != "" || previewDescription != "" || previewType != "" {
				message.Preview = &adminv1.HistoricalLinkPreview{Url: previewURL, Title: previewTitle, Description: previewDescription, EmbedType: previewType}
			}
			request := &adminv1.ImportMessageRequest{RoomId: roomID, Message: message, InReplyTo: inReplyTo, AttachmentAssetIds: assetIDs}
			if threadRootID != "" && createThread {
				return errors.New("choose either --thread-id or --create-thread")
			}
			if threadRootID != "" {
				request.Thread = &adminv1.ImportMessageRequest_ThreadRootEventId{ThreadRootEventId: threadRootID}
			}
			if createThread {
				request.Thread = &adminv1.ImportMessageRequest_CreateThread{CreateThread: &adminv1.HistoricalThreadCreation{}}
			}
			if idempotencyKey != "" {
				request.Retry = &adminv1.ImportMessageRequest_IdempotencyKey{IdempotencyKey: idempotencyKey}
			}
			if editedAt != "" {
				edited, err := time.Parse(time.RFC3339Nano, editedAt)
				if err != nil {
					return fmt.Errorf("--edited-at: %w", err)
				}
				message.EditedAt = timestamppb.New(edited)
			}
			client, err := apiClient(adminv1connect.NewAdminImportServiceClient)
			if err != nil {
				return err
			}
			response, err := client.ImportMessage(cmd.Context(), operatorRequest(request))
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			return printOperatorOutput(out, response.Msg, func() { fmt.Fprintln(out, response.Msg.GetMessageId()) })
		},
	}
	cmd.Flags().StringVar(&roomID, "room-id", "", "channel room ID")
	cmd.Flags().StringVar(&authorID, "author-id", "", "mapped Chatto author ID")
	cmd.Flags().StringVar(&createdAt, "created-at", "", "original creation time in RFC3339")
	cmd.Flags().StringVar(&editedAt, "edited-at", "", "original edit time in RFC3339")
	cmd.Flags().StringVar(&inReplyTo, "in-reply-to", "", "Chatto message ID in the same room")
	cmd.Flags().StringVar(&threadRootID, "thread-id", "", "thread ID (the root message ID) to place the message in")
	cmd.Flags().StringVar(&idempotencyKey, "idempotency-key", "", "UUID for exact retries within 30 minutes of the first attempt")
	cmd.Flags().BoolVar(&createThread, "create-thread", false, "establish an empty thread on the imported root")
	cmd.Flags().BoolVar(&deleted, "deleted", false, "import a native tombstone without body, attachments, preview, or edit time")
	cmd.MarkFlagsMutuallyExclusive("thread-id", "create-thread")
	cmd.Flags().StringSliceVar(&assetIDs, "attachment-asset-id", nil, "attachment asset ID (repeatable)")
	cmd.Flags().StringVar(&body, "body", "", "message body text")
	cmd.Flags().StringVar(&bodyFile, "body-file", "", "read message body from a local file")
	cmd.Flags().BoolVar(&bodyStdin, "body-stdin", false, "read message body from standard input")
	cmd.Flags().StringVar(&previewURL, "preview-url", "", "exported preview URL")
	cmd.Flags().StringVar(&previewTitle, "preview-title", "", "exported preview title")
	cmd.Flags().StringVar(&previewDescription, "preview-description", "", "exported preview description")
	cmd.Flags().StringVar(&previewType, "preview-type", "", "exported preview type")
	return cmd
}

func operatorReactionImportCmd() *cobra.Command {
	var roomID, messageID, userID, emoji string
	cmd := &cobra.Command{
		Use: "import-reaction", Short: "Import a historical reaction for a mapped user", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if strings.TrimSpace(roomID) == "" || strings.TrimSpace(messageID) == "" || strings.TrimSpace(userID) == "" || strings.TrimSpace(emoji) == "" {
				return errors.New("--room-id, --message-event-id, --user-id, and --emoji are required")
			}
			client, err := apiClient(adminv1connect.NewAdminImportServiceClient)
			if err != nil {
				return err
			}
			response, err := client.ImportReaction(cmd.Context(), operatorRequest(&adminv1.ImportReactionRequest{
				RoomId: roomID, MessageEventId: messageID, UserId: userID, Emoji: emoji,
			}))
			if err != nil {
				return err
			}
			return printOperatorOutput(cmd.OutOrStdout(), response.Msg, func() { fmt.Fprintln(cmd.OutOrStdout(), response.Msg.GetAdded()) })
		},
	}
	cmd.Flags().StringVar(&roomID, "room-id", "", "active channel room ID")
	cmd.Flags().StringVar(&messageID, "message-event-id", "", "message or channel echo ID")
	cmd.Flags().StringVar(&userID, "user-id", "", "mapped Chatto reactor ID")
	cmd.Flags().StringVar(&emoji, "emoji", "", "reaction name without colons")
	return cmd
}
