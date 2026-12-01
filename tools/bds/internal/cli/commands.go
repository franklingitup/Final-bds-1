package cli

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

type rootOptions struct {
	configPath string
	apiURL     string
	token      string
	org        string
	jsonOutput bool
	cfg        Config
	client     *APIClient
}

type clusterView struct {
	ID                string `json:"id"`
	Name              string `json:"name"`
	Status            string `json:"status"`
	KubernetesVersion string `json:"kubernetesVersion"`
	NodeCount         int    `json:"nodeCount"`
}

type deploymentView struct {
	ID              string `json:"id"`
	ApplicationID   string `json:"applicationId"`
	ClusterID       string `json:"clusterId"`
	Image           string `json:"image"`
	Status          string `json:"status"`
	ReadyReplicas   int    `json:"readyReplicas"`
	DesiredReplicas int    `json:"desiredReplicas"`
}

type podView struct {
	Namespace       string `json:"namespace"`
	Name            string `json:"name"`
	Phase           string `json:"phase"`
	ReadyContainers int    `json:"readyContainers"`
	TotalContainers int    `json:"totalContainers"`
	RestartCount    int    `json:"restartCount"`
	Node            string `json:"node"`
	OwnerKind       string `json:"ownerKind"`
	OwnerName       string `json:"ownerName"`
}

type logResponse struct {
	Status string `json:"status"`
	Data   struct {
		Result []struct {
			Stream map[string]string `json:"stream"`
			Values [][2]string       `json:"values"`
		} `json:"result"`
	} `json:"data"`
}

func NewRootCommand() *cobra.Command {
	opts := &rootOptions{}
	cmd := &cobra.Command{
		Use:           "bds",
		Short:         "BDS Platform command-line client",
		SilenceUsage:  true,
		SilenceErrors: true,
		PersistentPreRunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := loadConfig(opts.configPath)
			if err != nil {
				return err
			}
			if opts.apiURL != "" {
				cfg.APIURL = strings.TrimRight(opts.apiURL, "/")
			}
			if opts.token != "" {
				cfg.Token = opts.token
			}
			if opts.org != "" {
				cfg.DefaultOrg = opts.org
			}
			opts.cfg = cfg
			if cmd.Name() == "login" {
				return nil
			}
			if cfg.APIURL == "" || cfg.Token == "" {
				return fmt.Errorf("not logged in: run `bds login --api-url URL --token TOKEN --org ORG_ID`")
			}
			opts.client = newAPIClient(cfg.APIURL, cfg.Token)
			return nil
		},
	}
	cmd.PersistentFlags().StringVar(&opts.configPath, "config", "", "config file (default ~/.bds/config.json)")
	cmd.PersistentFlags().StringVar(&opts.apiURL, "api-url", "", "gateway API URL")
	cmd.PersistentFlags().StringVar(&opts.token, "token", "", "Bearer API token")
	cmd.PersistentFlags().StringVar(&opts.org, "org", "", "organization ID")
	cmd.PersistentFlags().BoolVar(&opts.jsonOutput, "json", false, "print JSON")

	cmd.AddCommand(newLoginCommand(opts))
	cmd.AddCommand(newWhoamiCommand(opts))
	cmd.AddCommand(newClustersCommand(opts))
	cmd.AddCommand(newDeploymentsCommand(opts))
	cmd.AddCommand(newPodsCommand(opts))
	cmd.AddCommand(newLogsCommand(opts))
	return cmd
}

func (o *rootOptions) requireOrg() (string, error) {
	if strings.TrimSpace(o.cfg.DefaultOrg) == "" {
		return "", fmt.Errorf("organization is required: use --org or set defaultOrg with `bds login`")
	}
	return o.cfg.DefaultOrg, nil
}

func newLoginCommand(opts *rootOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "login",
		Short: "Save gateway API token and defaults",
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg := opts.cfg
			if cfg.APIURL == "" || cfg.Token == "" || cfg.DefaultOrg == "" {
				return fmt.Errorf("--api-url, --token, and --org are required")
			}
			if err := saveConfig(opts.configPath, cfg); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Logged in to %s (default org %s)\n", cfg.APIURL, cfg.DefaultOrg)
			return nil
		},
	}
}

func newWhoamiCommand(opts *rootOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "whoami",
		Short: "Show the configured API identity",
		RunE: func(cmd *cobra.Command, _ []string) error {
			org, err := opts.requireOrg()
			if err != nil {
				return err
			}
			var probe struct {
				Items []clusterView `json:"items"`
			}
			if err := opts.client.do(cmd.Context(), http.MethodGet,
				"/v1/organizations/"+url.PathEscape(org)+"/clusters?limit=1", nil, &probe); err != nil {
				return err
			}
			claims, err := decodeTokenClaims(opts.cfg.Token)
			if err != nil {
				return err
			}
			if opts.jsonOutput {
				return writeJSON(cmd.OutOrStdout(), claims)
			}
			rows := make([][]string, 0, len(claims))
			for _, key := range []string{"sub", "org_id", "scopes", "iss", "exp"} {
				if value, ok := claims[key]; ok {
					rows = append(rows, []string{key, fmt.Sprint(value)})
				}
			}
			return writeTable(cmd.OutOrStdout(), []string{"FIELD", "VALUE"}, rows)
		},
	}
}

func decodeTokenClaims(token string) (map[string]any, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return nil, fmt.Errorf("configured token is not a JWT API key")
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, fmt.Errorf("decode token claims: %w", err)
	}
	var claims map[string]any
	if err := json.Unmarshal(payload, &claims); err != nil {
		return nil, fmt.Errorf("parse token claims: %w", err)
	}
	return claims, nil
}

func newClustersCommand(opts *rootOptions) *cobra.Command {
	parent := &cobra.Command{Use: "clusters", Short: "Manage clusters"}
	parent.AddCommand(&cobra.Command{
		Use:   "list",
		Short: "List clusters",
		RunE: func(cmd *cobra.Command, _ []string) error {
			org, err := opts.requireOrg()
			if err != nil {
				return err
			}
			var response struct {
				Items []clusterView `json:"items"`
			}
			if err := opts.client.do(cmd.Context(), http.MethodGet,
				"/v1/organizations/"+url.PathEscape(org)+"/clusters?limit=100", nil, &response); err != nil {
				return err
			}
			if opts.jsonOutput {
				return writeJSON(cmd.OutOrStdout(), response.Items)
			}
			rows := make([][]string, 0, len(response.Items))
			for _, item := range response.Items {
				rows = append(rows, []string{item.ID, item.Name, item.Status, item.KubernetesVersion, strconv.Itoa(item.NodeCount)})
			}
			return writeTable(cmd.OutOrStdout(), []string{"ID", "NAME", "STATUS", "KUBERNETES", "NODES"}, rows)
		},
	})
	return parent
}

func newPodsCommand(opts *rootOptions) *cobra.Command {
	var clusterID, namespace, phase string
	cmd := &cobra.Command{
		Use:   "pods",
		Short: "List the latest pod inventory",
		RunE: func(cmd *cobra.Command, _ []string) error {
			org, err := opts.requireOrg()
			if err != nil {
				return err
			}
			if clusterID == "" {
				return fmt.Errorf("--cluster is required")
			}
			query := url.Values{}
			if namespace != "" {
				query.Set("namespace", namespace)
			}
			if phase != "" {
				query.Set("phase", phase)
			}
			path := "/v1/organizations/" + url.PathEscape(org) + "/clusters/" + url.PathEscape(clusterID) + "/pods"
			if encoded := query.Encode(); encoded != "" {
				path += "?" + encoded
			}
			var response struct {
				Items []podView `json:"items"`
			}
			if err := opts.client.do(cmd.Context(), http.MethodGet, path, nil, &response); err != nil {
				return err
			}
			if opts.jsonOutput {
				return writeJSON(cmd.OutOrStdout(), response.Items)
			}
			rows := make([][]string, 0, len(response.Items))
			for _, item := range response.Items {
				owner := item.OwnerKind
				if item.OwnerName != "" {
					owner += "/" + item.OwnerName
				}
				rows = append(rows, []string{
					item.Namespace, item.Name, item.Phase,
					fmt.Sprintf("%d/%d", item.ReadyContainers, item.TotalContainers),
					strconv.Itoa(item.RestartCount), item.Node, owner,
				})
			}
			return writeTable(cmd.OutOrStdout(), []string{"NAMESPACE", "NAME", "PHASE", "READY", "RESTARTS", "NODE", "OWNER"}, rows)
		},
	}
	cmd.Flags().StringVar(&clusterID, "cluster", "", "cluster ID")
	cmd.Flags().StringVar(&namespace, "namespace", "", "filter by namespace")
	cmd.Flags().StringVar(&phase, "phase", "", "filter by phase")
	return cmd
}

func newDeploymentsCommand(opts *rootOptions) *cobra.Command {
	parent := &cobra.Command{Use: "deployments", Short: "Manage deployments"}
	parent.AddCommand(newDeploymentsListCommand(opts))
	parent.AddCommand(newDeploymentCreateCommand(opts))
	parent.AddCommand(newDeploymentRollbackCommand(opts))
	return parent
}

func newDeploymentsListCommand(opts *rootOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List deployments",
		RunE: func(cmd *cobra.Command, _ []string) error {
			org, err := opts.requireOrg()
			if err != nil {
				return err
			}
			var response struct {
				Items []deploymentView `json:"items"`
			}
			if err := opts.client.do(cmd.Context(), http.MethodGet,
				"/v1/organizations/"+url.PathEscape(org)+"/deployments?limit=100", nil, &response); err != nil {
				return err
			}
			if opts.jsonOutput {
				return writeJSON(cmd.OutOrStdout(), response.Items)
			}
			rows := make([][]string, 0, len(response.Items))
			for _, item := range response.Items {
				rows = append(rows, []string{
					item.ID, item.Image, item.Status,
					fmt.Sprintf("%d/%d", item.ReadyReplicas, item.DesiredReplicas),
					item.ClusterID,
				})
			}
			return writeTable(cmd.OutOrStdout(), []string{"ID", "IMAGE", "STATUS", "READY", "CLUSTER"}, rows)
		},
	}
}

func newDeploymentCreateCommand(opts *rootOptions) *cobra.Command {
	var applicationID, clusterID, image string
	var replicas, port int
	cmd := &cobra.Command{
		Use:   "create",
		Short: "Create an image-based deployment",
		RunE: func(cmd *cobra.Command, _ []string) error {
			org, err := opts.requireOrg()
			if err != nil {
				return err
			}
			if applicationID == "" || clusterID == "" || image == "" {
				return fmt.Errorf("--application, --cluster, and --image are required")
			}
			body := map[string]any{
				"applicationId": applicationID,
				"clusterId":     clusterID,
				"image":         image,
				"replicas":      replicas,
			}
			if port > 0 {
				body["port"] = port
			}
			var response json.RawMessage
			if err := opts.client.do(cmd.Context(), http.MethodPost,
				"/v1/organizations/"+url.PathEscape(org)+"/deployments", body, &response); err != nil {
				return err
			}
			if opts.jsonOutput {
				var value any
				if err := json.Unmarshal(response, &value); err != nil {
					return err
				}
				return writeJSON(cmd.OutOrStdout(), value)
			}
			var result struct {
				Deployment deploymentView `json:"deployment"`
			}
			if err := json.Unmarshal(response, &result); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Created deployment %s (%s)\n", result.Deployment.ID, result.Deployment.Status)
			return nil
		},
	}
	cmd.Flags().StringVar(&applicationID, "application", "", "application ID")
	cmd.Flags().StringVar(&clusterID, "cluster", "", "cluster ID")
	cmd.Flags().StringVar(&image, "image", "", "container image")
	cmd.Flags().IntVar(&replicas, "replicas", 1, "replica count")
	cmd.Flags().IntVar(&port, "port", 0, "container port")
	return cmd
}

func newDeploymentRollbackCommand(opts *rootOptions) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "rollback DEPLOYMENT_ID",
		Short: "Roll back a deployment",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			org, err := opts.requireOrg()
			if err != nil {
				return err
			}
			var response any
			if err := opts.client.do(cmd.Context(), http.MethodPost,
				"/v1/organizations/"+url.PathEscape(org)+"/deployments/"+url.PathEscape(args[0])+"/rollback",
				map[string]any{}, &response); err != nil {
				return err
			}
			if opts.jsonOutput {
				return writeJSON(cmd.OutOrStdout(), response)
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Rollback requested for deployment %s\n", args[0])
			return nil
		},
	}
	return cmd
}

func newLogsCommand(opts *rootOptions) *cobra.Command {
	var deploymentID, pod, rawQuery, since string
	var limit int
	var follow bool
	var interval time.Duration
	cmd := &cobra.Command{
		Use:   "logs",
		Short: "Query or follow pod logs",
		RunE: func(cmd *cobra.Command, _ []string) error {
			org, err := opts.requireOrg()
			if err != nil {
				return err
			}
			query := rawQuery
			if query == "" {
				labels := make([]string, 0, 2)
				if deploymentID != "" {
					labels = append(labels, `deployment_id="`+escapeLogLabel(deploymentID)+`"`)
				}
				if pod != "" {
					labels = append(labels, `pod="`+escapeLogLabel(pod)+`"`)
				}
				if len(labels) == 0 {
					return fmt.Errorf("one of --deployment, --pod, or --query is required")
				}
				query = "{" + strings.Join(labels, ",") + "}"
			}
			return followLogs(cmd.Context(), cmd, opts, org, query, since, limit, follow, interval)
		},
	}
	cmd.Flags().StringVar(&deploymentID, "deployment", "", "deployment ID")
	cmd.Flags().StringVar(&pod, "pod", "", "pod name")
	cmd.Flags().StringVar(&rawQuery, "query", "", "raw Loki query")
	cmd.Flags().StringVar(&since, "since", "-1h", "query start, for example -10m")
	cmd.Flags().IntVar(&limit, "limit", 100, "maximum lines per query")
	cmd.Flags().BoolVarP(&follow, "follow", "f", false, "poll continuously")
	cmd.Flags().DurationVar(&interval, "interval", 2*time.Second, "follow polling interval")
	return cmd
}

func followLogs(ctx context.Context, cmd *cobra.Command, opts *rootOptions, org, query, since string, limit int, follow bool, interval time.Duration) error {
	seen := map[string]struct{}{}
	for {
		var response logResponse
		body := map[string]any{
			"query": query, "start": since, "limit": limit, "direction": "backward",
		}
		if err := opts.client.do(ctx, http.MethodPost,
			"/v1/organizations/"+url.PathEscape(org)+"/logs/query", body, &response); err != nil {
			return err
		}
		if opts.jsonOutput {
			if err := writeJSON(cmd.OutOrStdout(), response); err != nil {
				return err
			}
		} else if err := writeLogLines(cmd, response, seen); err != nil {
			return err
		}
		if !follow {
			return nil
		}
		timer := time.NewTimer(interval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil
		case <-timer.C:
		}
	}
}

type logLine struct {
	timestamp string
	pod       string
	line      string
}

func writeLogLines(cmd *cobra.Command, response logResponse, seen map[string]struct{}) error {
	lines := make([]logLine, 0)
	for _, stream := range response.Data.Result {
		for _, value := range stream.Values {
			key := value[0] + "\x00" + value[1]
			if _, ok := seen[key]; ok {
				continue
			}
			seen[key] = struct{}{}
			lines = append(lines, logLine{
				timestamp: value[0],
				pod:       stream.Stream["pod"],
				line:      value[1],
			})
		}
	}
	sort.Slice(lines, func(i, j int) bool { return lines[i].timestamp < lines[j].timestamp })
	rows := make([][]string, 0, len(lines))
	for _, item := range lines {
		rows = append(rows, []string{formatLogTimestamp(item.timestamp), item.pod, item.line})
	}
	if len(rows) == 0 {
		return nil
	}
	return writeTable(cmd.OutOrStdout(), []string{"TIME", "POD", "LINE"}, rows)
}

func formatLogTimestamp(raw string) string {
	nanos, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return raw
	}
	return time.Unix(0, nanos).Local().Format(time.RFC3339)
}

func escapeLogLabel(value string) string {
	return strings.ReplaceAll(strings.ReplaceAll(value, `\`, `\\`), `"`, `\"`)
}
