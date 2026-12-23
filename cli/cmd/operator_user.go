package cmd

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"syscall"

	"connectrpc.com/connect"
	adminv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/admin/v1"
	"github.com/chattocorp/chatto/cli/internal/pb/chatto/admin/v1/adminv1connect"
	apiv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/api/v1"
	"github.com/chattocorp/chatto/cli/internal/pb/chatto/api/v1/apiv1connect"
	"github.com/spf13/cobra"
	"golang.org/x/term"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
)

var operatorUserCmd = &cobra.Command{
	Use:   "user",
	Short: "Manage users through the public API",
}

func init() {
	addAPICommand(operatorUserCmd)
	operatorUserCmd.AddCommand(
		operatorUserListCmd(),
		operatorUserGetCmd(),
		operatorUserCreateCmd(),
		operatorUserUpdateCmd(),
		operatorUserSetPasswordCmd(),
		operatorUserClearUsernameCooldownCmd(),
		operatorUserDeleteCmd(),
		operatorUserAddEmailCmd(),
		operatorUserRoleCmd(),
		operatorUserIdentityCmd(),
	)
}

func operatorUserListCmd() *cobra.Command {
	var search string
	var limit int32
	var offset int32
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List users",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := apiClient(adminv1connect.NewAdminUserServiceClient)
			if err != nil {
				return err
			}
			requestLimit := min(max(limit, 0), 100)
			if offset < 0 {
				return errors.New("--offset must be greater than or equal to 0")
			}
			page, err := listCLIUsers(cmd.Context(), client, search, &apiv1.PageRequest{Limit: requestLimit, Offset: offset})
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			return printOperatorOutput(out, page, func() {
				for _, user := range page.Members {
					printOperatorUserLine(out, user)
				}
				page := page.Page
				totalCount := page.GetTotalCount()
				hasMore := page.GetHasMore()
				fmt.Fprintf(out, "total=%d has_more=%t\n", totalCount, hasMore)
			})
		},
	}
	cmd.Flags().StringVar(&search, "search", "", "search login/display name or exact verified email")
	cmd.Flags().Int32Var(&limit, "limit", 20, "maximum users to return")
	cmd.Flags().Int32Var(&offset, "offset", 0, "zero-based result offset")
	return cmd
}

func operatorUserGetCmd() *cobra.Command {
	var login, email string
	cmd := &cobra.Command{
		Use:   "get [USER_ID]",
		Short: "Get a user by ID, login, or verified email",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			selectors := len(args)
			if cmd.Flags().Changed("login") {
				selectors++
			}
			if cmd.Flags().Changed("email") {
				selectors++
			}
			if selectors != 1 {
				return errors.New("provide exactly one of USER_ID, --login, or --email")
			}
			request := &adminv1.GetMemberRequest{}
			if len(args) == 1 {
				if strings.TrimSpace(args[0]) == "" {
					return errors.New("USER_ID must not be empty")
				}
				request.Target = &adminv1.GetMemberRequest_UserId{UserId: args[0]}
			} else if cmd.Flags().Changed("login") {
				if strings.TrimSpace(login) == "" {
					return errors.New("--login must not be empty")
				}
				request.Target = &adminv1.GetMemberRequest_Login{Login: login}
			} else {
				if strings.TrimSpace(email) == "" {
					return errors.New("--email must not be empty")
				}
				request.Target = &adminv1.GetMemberRequest_VerifiedEmail{VerifiedEmail: email}
			}
			client, err := apiClient(adminv1connect.NewAdminUserServiceClient)
			if err != nil {
				return err
			}
			resp, err := client.GetMember(cmd.Context(), operatorRequest(request))
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			return printOperatorOutput(out, &adminv1.GetMemberResponse{Member: cliMember(resp.Msg.Member), Roles: resp.Msg.Roles, AvailablePermissions: resp.Msg.AvailablePermissions}, func() { printOperatorUserLine(out, resp.Msg.GetMember()) })
		},
	}
	cmd.Flags().StringVar(&login, "login", "", "find a user by exact login")
	cmd.Flags().StringVar(&email, "email", "", "find a user by exact verified email")
	return cmd
}

func operatorUserClearUsernameCooldownCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "clear-username-cooldown USER_ID",
		Short: "Allow a user to change their username again",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if strings.TrimSpace(args[0]) == "" {
				return errors.New("USER_ID must not be empty")
			}
			client, err := apiClient(adminv1connect.NewAdminUserServiceClient)
			if err != nil {
				return err
			}
			_, err = client.ClearUsernameCooldown(cmd.Context(), operatorRequest(&adminv1.ClearUsernameCooldownRequest{UserId: args[0]}))
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			return printOperatorOutput(out, cliFields{"cleared": true}, func() { fmt.Fprintf(out, "cleared username cooldown for user %s\n", args[0]) })
		},
	}
}

func operatorUserCreateCmd() *cobra.Command {
	var login string
	var displayName string
	var password string
	var passwordFile string
	var passwordStdin bool
	var verifiedEmail string
	var roles []string
	cmd := &cobra.Command{
		Use:   "create",
		Short: "Create a user",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if strings.TrimSpace(login) == "" {
				return errors.New("--login is required")
			}
			passwordSet := cmd.Flags().Changed("password") || passwordFile != "" || passwordStdin
			if err := validateSecretSources(
				secretSource{name: "--password", selected: cmd.Flags().Changed("password")},
				secretSource{name: "--password-file", selected: passwordFile != ""},
				secretSource{name: "--password-stdin", selected: passwordStdin},
			); err != nil {
				return err
			}
			if passwordFile != "" {
				fromFile, err := readSecretFile(passwordFile)
				if err != nil {
					return err
				}
				password = fromFile
			}
			if passwordStdin {
				fromStdin, err := readSecretStdin()
				if err != nil {
					return err
				}
				password = fromStdin
			}
			if !passwordSet && term.IsTerminal(int(syscall.Stdin)) {
				prompted, err := readPassword("Password (leave empty for no password): ")
				if err != nil {
					return err
				}
				password = prompted
			}
			client, err := apiClient(adminv1connect.NewAdminUserServiceClient)
			if err != nil {
				return err
			}
			var supplied *string
			if password != "" {
				supplied = &password
			}
			resp, err := client.CreateUser(cmd.Context(), operatorRequest(&adminv1.CreateUserRequest{
				Login:         login,
				DisplayName:   displayName,
				Password:      supplied,
				VerifiedEmail: verifiedEmail,
				RoleNames:     roles,
			}))
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			return printOperatorOutput(out, cliFields{"member": cliMember(resp.Msg.Member)}, func() { printOperatorUserLine(out, resp.Msg.GetMember()) })
		},
	}
	cmd.Flags().StringVar(&login, "login", "", "login for the new user")
	cmd.Flags().StringVar(&displayName, "display-name", "", "display name; defaults to login")
	cmd.Flags().StringVar(&password, "password", "", "password for the new user; prefer --password-stdin or --password-file for automation")
	cmd.Flags().StringVar(&passwordFile, "password-file", "", "file containing the password for the new user")
	cmd.Flags().BoolVar(&passwordStdin, "password-stdin", false, "read the password for the new user from stdin")
	cmd.Flags().StringVar(&verifiedEmail, "verified-email", "", "email to add as already verified")
	cmd.Flags().StringArrayVar(&roles, "role", nil, "role to assign; repeatable")
	return cmd
}

func operatorUserUpdateCmd() *cobra.Command {
	var newLogin string
	var displayName string
	cmd := &cobra.Command{
		Use:   "update USER_ID",
		Short: "Update a user's profile fields",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !cmd.Flags().Changed("new-login") && !cmd.Flags().Changed("display-name") {
				return errors.New("provide --new-login and/or --display-name")
			}
			client, err := apiClient(adminv1connect.NewAdminUserServiceClient)
			if err != nil {
				return err
			}
			req := &apiv1.UpdateUserProfileRequest{UserId: args[0], UpdateMask: &fieldmaskpb.FieldMask{}}
			if cmd.Flags().Changed("new-login") {
				req.Login = &newLogin
				req.UpdateMask.Paths = append(req.UpdateMask.Paths, "login")
			}
			if cmd.Flags().Changed("display-name") {
				req.DisplayName = &displayName
				req.UpdateMask.Paths = append(req.UpdateMask.Paths, "display_name")
			}
			profiles, err := apiClient(apiv1connect.NewUserServiceClient)
			if err != nil {
				return err
			}
			updated, err := profiles.UpdateUserProfile(cmd.Context(), operatorRequest(req))
			if err != nil {
				return err
			}
			resp, err := client.GetMember(cmd.Context(), operatorRequest(&adminv1.GetMemberRequest{Target: &adminv1.GetMemberRequest_UserId{UserId: args[0]}}))
			if err != nil {
				return fmt.Errorf("profile updated but could not read member: %w", err)
			}
			out := cmd.OutOrStdout()
			return printOperatorOutput(out, cliFields{"user": updated.Msg.User, "member": cliMember(resp.Msg.Member)}, func() { printOperatorUserLine(out, resp.Msg.GetMember()) })
		},
	}
	cmd.Flags().StringVar(&newLogin, "new-login", "", "new login")
	cmd.Flags().StringVar(&displayName, "display-name", "", "new display name")
	return cmd
}

func operatorUserSetPasswordCmd() *cobra.Command {
	var password string
	var passwordFile string
	var passwordStdin bool
	cmd := &cobra.Command{
		Use:     "set-password USER_ID",
		Aliases: []string{"setpassword"},
		Short:   "Set a user's password",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := validateSecretSources(
				secretSource{name: "--password", selected: cmd.Flags().Changed("password")},
				secretSource{name: "--password-file", selected: passwordFile != ""},
				secretSource{name: "--password-stdin", selected: passwordStdin},
			); err != nil {
				return err
			}
			if passwordFile != "" {
				fromFile, err := readSecretFile(passwordFile)
				if err != nil {
					return err
				}
				password = fromFile
			}
			if passwordStdin {
				fromStdin, err := readSecretStdin()
				if err != nil {
					return err
				}
				password = fromStdin
			}
			if !cmd.Flags().Changed("password") && passwordFile == "" && !passwordStdin {
				if !term.IsTerminal(int(syscall.Stdin)) {
					return errors.New("--password, --password-file, or --password-stdin is required when stdin is not a terminal")
				}
				var err error
				password, err = readRequiredPassword("New password: ")
				if err != nil {
					return err
				}
			}
			if password == "" {
				return errors.New("password cannot be empty")
			}
			client, err := apiClient(adminv1connect.NewAdminUserServiceClient)
			if err != nil {
				return err
			}
			resp, err := client.ChangeUserPassword(cmd.Context(), operatorRequest(&adminv1.ChangeUserPasswordRequest{
				UserId:   args[0],
				Password: password,
			}))
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			return printOperatorOutput(out, cliFields{"member": cliMember(resp.Msg.Member)}, func() { printOperatorUserLine(out, resp.Msg.GetMember()) })
		},
	}
	cmd.Flags().StringVar(&password, "password", "", "new password; prefer --password-stdin or --password-file for automation")
	cmd.Flags().StringVar(&passwordFile, "password-file", "", "file containing the new password")
	cmd.Flags().BoolVar(&passwordStdin, "password-stdin", false, "read the new password from stdin")
	return cmd
}

func operatorUserDeleteCmd() *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:   "delete USER_ID",
		Short: "Permanently delete a user",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := apiClient(adminv1connect.NewAdminUserServiceClient)
			if err != nil {
				return err
			}
			if !yes {
				if !term.IsTerminal(int(syscall.Stdin)) {
					return errors.New("--yes is required when stdin is not a terminal")
				}
				if err := confirmDeletion(args[0]); err != nil {
					return err
				}
			}
			_, err = client.DeleteUser(cmd.Context(), operatorRequest(&adminv1.DeleteUserRequest{UserId: args[0]}))
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			return printOperatorOutput(out, cliFields{"deleted": true}, func() { fmt.Fprintf(out, "deleted user %s\n", args[0]) })
		},
	}
	cmd.Flags().BoolVar(&yes, "yes", false, "confirm irreversible user deletion")
	return cmd
}

func operatorUserAddEmailCmd() *cobra.Command {
	var email string
	cmd := &cobra.Command{
		Use:   "add-email USER_ID --email EMAIL",
		Short: "Add a verified email address",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if strings.TrimSpace(email) == "" {
				return errors.New("--email is required")
			}
			client, err := apiClient(adminv1connect.NewAdminUserServiceClient)
			if err != nil {
				return err
			}
			resp, err := client.AddVerifiedEmail(cmd.Context(), operatorRequest(&adminv1.AddVerifiedEmailRequest{
				UserId: args[0],
				Email:  email,
			}))
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			return printOperatorOutput(out, cliFields{"member": cliMember(resp.Msg.Member)}, func() { printOperatorUserLine(out, resp.Msg.GetMember()) })
		},
	}
	cmd.Flags().StringVar(&email, "email", "", "email address to add as already verified")
	return cmd
}

func operatorUserRoleCmd() *cobra.Command {
	roleCmd := &cobra.Command{
		Use:   "role",
		Short: "Manage user roles",
	}
	addCmd := &cobra.Command{
		Use:   "add USER_ID ROLE",
		Short: "Assign a role",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := apiClient(adminv1connect.NewAdminUserServiceClient)
			if err != nil {
				return err
			}
			resp, err := client.AssignRole(cmd.Context(), operatorRequest(&adminv1.AssignRoleRequest{
				UserId:   args[0],
				RoleName: args[1],
			}))
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			return printOperatorOutput(out, cliFields{"member": cliMember(resp.Msg.Member)}, func() { printOperatorUserLine(out, resp.Msg.GetMember()) })
		},
	}
	roleCmd.AddCommand(addCmd)

	removeCmd := &cobra.Command{
		Use:     "remove USER_ID ROLE",
		Aliases: []string{"rm"},
		Short:   "Revoke a role",
		Args:    cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := apiClient(adminv1connect.NewAdminUserServiceClient)
			if err != nil {
				return err
			}
			resp, err := client.RevokeRole(cmd.Context(), operatorRequest(&adminv1.RevokeRoleRequest{
				UserId:   args[0],
				RoleName: args[1],
			}))
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			return printOperatorOutput(out, cliFields{"member": cliMember(resp.Msg.Member)}, func() { printOperatorUserLine(out, resp.Msg.GetMember()) })
		},
	}
	roleCmd.AddCommand(removeCmd)
	return roleCmd
}

// secretSource pairs an input flag name with its selection state.
type secretSource struct {
	name     string
	selected bool
}

// validateSecretSources rejects multiple selected inputs and preserves flag order
// in the error message. Zero selected inputs permits an interactive prompt.
func validateSecretSources(sources ...secretSource) error {
	var set []string
	for _, source := range sources {
		if source.selected {
			set = append(set, source.name)
		}
	}
	if len(set) > 1 {
		return fmt.Errorf("provide only one of %s", strings.Join(set, ", "))
	}
	return nil
}

func readSecretFile(path string) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return trimSecretNewline(string(b)), nil
}

func readSecretStdin() (string, error) {
	b, err := io.ReadAll(os.Stdin)
	if err != nil {
		return "", err
	}
	return trimSecretNewline(string(b)), nil
}

func trimSecretNewline(s string) string {
	return strings.TrimRight(s, "\r\n")
}

func printOperatorUserLine(out io.Writer, member *adminv1.AdminMember) {
	if member == nil || member.GetUser() == nil {
		return
	}
	user := member.GetUser()
	roles := strings.Join(member.GetRoles(), ",")
	if roles == "" {
		roles = "-"
	}
	emailText := strings.Join(member.GetVerifiedEmails(), ",")
	if emailText == "" {
		emailText = "-"
	}
	fmt.Fprintf(out, "%s\t%s\t%s\troles=%s\temails=%s\n", user.GetId(), user.GetLogin(), user.GetDisplayName(), roles, emailText)
}

func readPassword(prompt string) (string, error) {
	fmt.Fprint(os.Stderr, prompt)
	pass, err := term.ReadPassword(int(syscall.Stdin))
	fmt.Fprintln(os.Stderr)
	if err != nil {
		return "", err
	}
	return string(pass), nil
}

func readRequiredPassword(prompt string) (string, error) {
	pass, err := readPassword(prompt)
	if err != nil {
		return "", err
	}
	if pass == "" {
		return "", errors.New("password cannot be empty")
	}
	return pass, nil
}

func confirmDeletion(userID string) error {
	fmt.Fprintf(os.Stderr, "Type DELETE %s to permanently delete this user: ", userID)
	confirmation, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil {
		return err
	}
	if strings.TrimSpace(confirmation) != "DELETE "+userID {
		return errors.New("delete confirmation did not match")
	}
	return nil
}

// cliMember keeps the existing command fields. Extra profile and viewer
// controls in the public admin response belong to interactive clients.
func cliMember(m *adminv1.AdminMember) *adminv1.AdminMember {
	return &adminv1.AdminMember{
		User: m.GetUser(), Roles: m.GetRoles(), CreatedAt: m.GetCreatedAt(),
		HasVerifiedEmail: m.GetHasVerifiedEmail(), VerifiedEmails: m.GetVerifiedEmails(),
		ViewerCanDeleteAccount: m.GetViewerCanDeleteAccount(),
	}
}

type cliUserPage struct {
	Members []*adminv1.AdminMember
	Roles   []*apiv1.Role
	Page    *apiv1.PageInfo
}

func (p cliUserPage) MarshalJSON() ([]byte, error) {
	fields := cliFields{"page": p.Page}
	if len(p.Members) > 0 {
		members := make([]*adminv1.AdminMember, 0, len(p.Members))
		for _, m := range p.Members {
			members = append(members, cliMember(m))
		}
		users, err := protoList(members)
		if err != nil {
			return nil, err
		}
		fields["users"] = users
	}
	if len(p.Roles) > 0 {
		roles, err := protoList(p.Roles)
		if err != nil {
			return nil, err
		}
		fields["roles"] = roles
	}
	return cliJSON(fields)
}

// listCLIUsers preserves the exact verified-email selector and directory order.
func listCLIUsers(ctx context.Context, c adminv1connect.AdminUserServiceClient, search string, page *apiv1.PageRequest) (*cliUserPage, error) {
	result := &cliUserPage{Page: &apiv1.PageInfo{}}
	if strings.Contains(search, "@") {
		r, err := c.GetMember(ctx, operatorRequest(&adminv1.GetMemberRequest{Target: &adminv1.GetMemberRequest_VerifiedEmail{VerifiedEmail: strings.TrimSpace(search)}}))
		if err == nil {
			result.Page.TotalCount = 1
			if page.Offset == 0 {
				result.Members = []*adminv1.AdminMember{r.Msg.Member}
			}
		} else if connect.CodeOf(err) != connect.CodeNotFound {
			return nil, err
		}
	} else {
		r, err := c.ListMembers(ctx, operatorRequest(&adminv1.ListMembersRequest{Search: search, Page: page}))
		if err != nil {
			return nil, err
		}
		result.Page = r.Msg.Page
		if ids := r.Msg.UserIds; len(ids) > 0 {
			batch, err := c.BatchGetMembers(ctx, operatorRequest(&adminv1.BatchGetMembersRequest{UserIds: ids}))
			if err != nil {
				return nil, err
			}
			byID := map[string]*adminv1.AdminMember{}
			for _, m := range batch.Msg.Members {
				byID[m.GetUser().GetId()] = m
			}
			for _, id := range ids {
				if byID[id] == nil {
					return nil, errors.New("member list changed during lookup, retry the list")
				}
				result.Members = append(result.Members, byID[id])
			}
			result.Roles = batch.Msg.Roles
			return result, nil
		}
	}
	roles, err := apiClient(adminv1connect.NewAdminRoleServiceClient)
	if err != nil {
		return nil, err
	}
	catalog, err := roles.ListRoles(ctx, operatorRequest(&adminv1.ListRolesRequest{}))
	if err != nil {
		return nil, err
	}
	for _, role := range catalog.Msg.Roles {
		result.Roles = append(result.Roles, role.Role)
	}
	return result, nil
}
