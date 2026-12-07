package cli

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spf13/cobra"
)

// Buckets are services of kind "bucket" (ADR 0017): S3-compatible object storage with one bucket
// and one key per environment.

type bucketInfo struct {
	Service         string `json:"service"`
	ServiceID       string `json:"serviceId"`
	Bucket          string `json:"bucket"`
	Endpoint        string `json:"endpoint"`
	Region          string `json:"region"`
	URLStyle        string `json:"urlStyle"`
	AccessKeyID     string `json:"accessKeyId,omitempty"`
	SecretAccessKey string `json:"secretAccessKey,omitempty"`
	Objects         *int64 `json:"objects,omitempty"`
	SizeBytes       *int64 `json:"sizeBytes,omitempty"`
}

// bucketServices lists the bucket services of the target environment.
func bucketServices(ctx context.Context, tg *target) ([]CanvasService, error) {
	svcs, err := tg.client.Canvas(ctx, tg.project.ID, tg.env.ID)
	if err != nil {
		return nil, err
	}
	var out []CanvasService
	for _, s := range svcs {
		if s.Service.Kind == "bucket" {
			out = append(out, s)
		}
	}
	return out, nil
}

// findBucket resolves a bucket by service name, service ID or bucket name; with no reference,
// the project's only bucket.
func findBucket(ctx context.Context, tg *target, ref string) (CanvasService, error) {
	bs, err := bucketServices(ctx, tg)
	if err != nil {
		return CanvasService{}, err
	}
	if ref == "" {
		switch len(bs) {
		case 0:
			return CanvasService{}, errors.New("the project has no bucket: create one with `servera bucket create`")
		case 1:
			return bs[0], nil
		}
		names := []string{}
		for _, b := range bs {
			names = append(names, b.Service.Name)
		}
		return CanvasService{}, fmt.Errorf("several buckets; name one: %s", strings.Join(names, ", "))
	}
	for _, b := range bs {
		if strings.EqualFold(b.Service.Name, ref) || b.Service.ID == ref || strings.EqualFold(b.Service.Slug, ref) {
			return b, nil
		}
	}
	for _, b := range bs { // the S3 bucket name
		if info, err := getBucket(ctx, tg, b); err == nil && info.Bucket == ref {
			return b, nil
		}
	}
	return CanvasService{}, fmt.Errorf("bucket %q not found", ref)
}

func getBucket(ctx context.Context, tg *target, b CanvasService) (bucketInfo, error) {
	var info bucketInfo
	err := tg.client.Do(ctx, http.MethodGet, "/services/"+b.Service.ID+"/bucket"+tg.envQ(), nil, &info)
	info.Service, info.ServiceID = b.Service.Name, b.Service.ID
	return info, err
}

// createBucket creates a bucket service and waits until its bucket exists.
func createBucket(ctx context.Context, tg *target, name string) (bucketInfo, error) {
	var sv Service
	if err := tg.client.Do(ctx, http.MethodPost, "/projects/"+tg.project.ID+"/services", map[string]string{"template": "bucket", "name": name}, &sv); err != nil {
		return bucketInfo{}, err
	}
	b := CanvasService{Service: sv}
	deadline := time.Now().Add(60 * time.Second)
	for {
		info, err := getBucket(ctx, tg, b)
		if err == nil {
			return info, nil
		}
		if time.Now().After(deadline) {
			return bucketInfo{}, fmt.Errorf("bucket %s was created but is not ready yet: %w", sv.Name, err)
		}
		select {
		case <-ctx.Done():
			return bucketInfo{}, ctx.Err()
		case <-time.After(time.Second):
		}
	}
}

func printBucketCredentials(info bucketInfo) {
	fmt.Printf("BUCKET=%s\nACCESS_KEY_ID=%s\nSECRET_ACCESS_KEY=%s\nREGION=%s\nENDPOINT=%s\n",
		info.Bucket, info.AccessKeyID, info.SecretAccessKey, info.Region, info.Endpoint)
}

func bucketCmd() *cobra.Command {
	var t targetFlags
	var asJSON, yes, reset bool
	c := &cobra.Command{Use: "bucket", Aliases: []string{"buckets"}, Short: "S3-compatible object storage buckets"}

	list := &cobra.Command{Use: "list", Aliases: []string{"ls"}, Short: "List the project's buckets in the environment", RunE: func(cmd *cobra.Command, _ []string) error {
		tg, err := resolve(cmd.Context(), t, false)
		if err != nil {
			return err
		}
		bs, err := bucketServices(cmd.Context(), tg)
		if err != nil {
			return err
		}
		infos := []bucketInfo{}
		for _, b := range bs {
			info, err := getBucket(cmd.Context(), tg, b)
			if err != nil {
				info = bucketInfo{Service: b.Service.Name, ServiceID: b.Service.ID}
			}
			info.AccessKeyID, info.SecretAccessKey = "", ""
			infos = append(infos, info)
		}
		if asJSON {
			return printJSON(infos)
		}
		if len(infos) == 0 {
			fmt.Println("No buckets. Create one with: servera bucket create <name>")
			return nil
		}
		rows := [][]string{{dim("SERVICE"), dim("BUCKET"), dim("OBJECTS"), dim("SIZE")}}
		for _, i := range infos {
			objects, size := "-", "-"
			if i.Objects != nil {
				objects = fmt.Sprint(*i.Objects)
			}
			if i.SizeBytes != nil {
				size = humanBytes(int(*i.SizeBytes))
			}
			rows = append(rows, []string{i.Service, firstNonEmpty(i.Bucket, dim("not created in this environment")), objects, size})
		}
		table(rows)
		return nil
	}}

	create := &cobra.Command{Use: "create [NAME]", Short: "Create a bucket (one bucket and key per environment)", Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			tg, err := resolve(cmd.Context(), t, false)
			if err != nil {
				return err
			}
			name := "Bucket"
			if len(args) == 1 {
				name = args[0]
			}
			info, err := createBucket(cmd.Context(), tg, name)
			if err != nil {
				return err
			}
			if asJSON {
				return printJSON(info)
			}
			fmt.Printf("%s %s at %s\n", green("✔ Created bucket"), bold(info.Bucket), info.Endpoint)
			fmt.Println(dim("Use it from a service with ${{" + info.Service + ".BUCKET}}, ${{" + info.Service + ".ACCESS_KEY_ID}}, ${{" + info.Service + ".SECRET_ACCESS_KEY}}, ${{" + info.Service + ".ENDPOINT}} and ${{" + info.Service + ".REGION}}."))
			return nil
		}}

	creds := &cobra.Command{Use: "credentials [BUCKET]", Aliases: []string{"creds"}, Short: "Show (or --reset) a bucket's S3 credentials", Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			tg, err := resolve(cmd.Context(), t, false)
			if err != nil {
				return err
			}
			ref := ""
			if len(args) == 1 {
				ref = args[0]
			}
			b, err := findBucket(cmd.Context(), tg, ref)
			if err != nil {
				return err
			}
			if reset {
				if err := confirm(fmt.Sprintf("Issue new credentials for %s? The current key stops working and services that use the bucket are redeployed.", b.Service.Name), yes); err != nil {
					return err
				}
				var out struct {
					Redeployed []string `json:"redeployed"`
				}
				if err := tg.client.Do(cmd.Context(), http.MethodPost, "/services/"+b.Service.ID+"/bucket/credentials"+tg.envQ(), map[string]any{}, &out); err != nil {
					return err
				}
				if !asJSON && len(out.Redeployed) > 0 {
					fmt.Println(dim("Redeploying " + strings.Join(out.Redeployed, ", ")))
				}
			}
			info, err := getBucket(cmd.Context(), tg, b)
			if err != nil {
				return err
			}
			if asJSON {
				return printJSON(info)
			}
			printBucketCredentials(info)
			return nil
		}}
	creds.Flags().BoolVar(&reset, "reset", false, "Issue a new key and revoke the current one")
	creds.Flags().BoolVarP(&yes, "yes", "y", false, "Skip confirmation")

	del := &cobra.Command{Use: "delete BUCKET", Aliases: []string{"rm", "remove"}, Short: "Delete a bucket service and its buckets in every environment", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			tg, err := resolve(cmd.Context(), t, false)
			if err != nil {
				return err
			}
			b, err := findBucket(cmd.Context(), tg, args[0])
			if err != nil {
				return err
			}
			if err := confirm(fmt.Sprintf("Delete bucket %s in every environment? Its keys stop working now and its data is removed after 48 hours.", b.Service.Name), yes); err != nil {
				return err
			}
			if err := tg.client.Do(cmd.Context(), http.MethodDelete, "/services/"+b.Service.ID, map[string]string{"confirmName": b.Service.Name}, nil); err != nil {
				return err
			}
			if !asJSON {
				fmt.Println(green("✔ Deleted ") + b.Service.Name)
			}
			return nil
		}}
	del.Flags().BoolVarP(&yes, "yes", "y", false, "Skip confirmation")

	for _, sc := range []*cobra.Command{list, create, creds, del} {
		addTargetFlags(sc, &t, false)
		sc.Flags().BoolVar(&asJSON, "json", false, "Output in JSON format")
	}
	c.AddCommand(list, create, creds, del)
	return c
}

func registerBucketTools(s *mcp.Server) {
	type bucketIn struct {
		projectIn
		Bucket string `json:"bucket,omitempty" jsonschema:"Bucket service name or S3 bucket name. Defaults to the project's only bucket."`
	}
	tool(s, "list-buckets", "S3-compatible buckets of a project in an environment, with object count and size (no secrets).", func(ctx context.Context, in projectIn) (any, error) {
		tg, err := resolve(ctx, in.flags(), false)
		if err != nil {
			return nil, err
		}
		bs, err := bucketServices(ctx, tg)
		if err != nil {
			return nil, err
		}
		out := []bucketInfo{}
		for _, b := range bs {
			info, _ := getBucket(ctx, tg, b)
			info.AccessKeyID, info.SecretAccessKey = "", ""
			out = append(out, info)
		}
		return out, nil
	}, readOnly)

	type createIn struct {
		projectIn
		Name string `json:"name,omitempty" jsonschema:"Name of the bucket service on the canvas (default Bucket)"`
	}
	tool(s, "create-bucket", "Create an S3-compatible bucket. Each environment gets its own bucket and key; services reference them with ${{<name>.BUCKET}}, ACCESS_KEY_ID, SECRET_ACCESS_KEY, ENDPOINT and REGION.", func(ctx context.Context, in createIn) (any, error) {
		tg, err := resolve(ctx, in.flags(), false)
		if err != nil {
			return nil, err
		}
		info, err := createBucket(ctx, tg, firstNonEmpty(in.Name, "Bucket"))
		info.SecretAccessKey = ""
		return info, err
	})

	tool(s, "get-bucket-credentials", "S3 credentials of a bucket in an environment: bucket name, endpoint, region, access key ID and secret. Treat the secret as sensitive.", func(ctx context.Context, in bucketIn) (any, error) {
		tg, err := resolve(ctx, in.flags(), false)
		if err != nil {
			return nil, err
		}
		b, err := findBucket(ctx, tg, in.Bucket)
		if err != nil {
			return nil, err
		}
		return getBucket(ctx, tg, b)
	}, readOnly)

	tool(s, "reset-bucket-credentials", "Issue a new key for a bucket in an environment and revoke the old one; services that reference the bucket are redeployed.", func(ctx context.Context, in bucketIn) (any, error) {
		tg, err := resolve(ctx, in.flags(), false)
		if err != nil {
			return nil, err
		}
		b, err := findBucket(ctx, tg, in.Bucket)
		if err != nil {
			return nil, err
		}
		var out map[string]any
		if err := tg.client.Do(ctx, http.MethodPost, "/services/"+b.Service.ID+"/bucket/credentials"+tg.envQ(), map[string]any{}, &out); err != nil {
			return nil, err
		}
		delete(out, "secretAccessKey")
		return out, nil
	}, destructive)

	tool(s, "delete-bucket", "Delete a bucket service in every environment: keys stop working at once, data is removed after 48 hours.", func(ctx context.Context, in bucketIn) (any, error) {
		tg, err := resolve(ctx, in.flags(), false)
		if err != nil {
			return nil, err
		}
		b, err := findBucket(ctx, tg, in.Bucket)
		if err != nil {
			return nil, err
		}
		return map[string]string{"deleted": b.Service.Name}, tg.client.Do(ctx, http.MethodDelete, "/services/"+b.Service.ID, map[string]string{"confirmName": b.Service.Name}, nil)
	}, destructive)
}
