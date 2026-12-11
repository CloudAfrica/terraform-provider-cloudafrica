package provider

import (
	"context"

	cloudafrica "github.com/CloudAfrica/cloudafrica-go"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                = &vpcResource{}
	_ resource.ResourceWithConfigure   = &vpcResource{}
	_ resource.ResourceWithImportState = &vpcResource{}
)

func NewVPCResource() resource.Resource { return &vpcResource{} }

type vpcResource struct {
	client *providerData
}

func (r *vpcResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_vpc"
}

func (r *vpcResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A virtual private cloud (VPC): a private network that your servers attach to.\n\n" +
			"Creating or renaming a VPC needs a token with the `write:network` scope, and reading it needs `read:network`. " +
			"Deleting it needs `protected:network`, paired if it is a personal token.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "Unique identifier of the VPC.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Display name of the VPC. Can be changed without rebuilding the VPC.",
				Required:            true,
			},
			"description": schema.StringAttribute{
				MarkdownDescription: "Description of the VPC. It can only be set when the VPC is created: " +
					"changing it afterwards is an error. To rebuild the VPC with a new description, run " +
					"`terraform taint cloudafrica_vpc.<name>`, change the description, and apply.",
				Optional:      true,
				PlanModifiers: []planmodifier.String{createOnly("cloudafrica_vpc")},
			},
			"status": schema.StringAttribute{
				MarkdownDescription: "Lifecycle status of the VPC, for example `active`.",
				Computed:            true,
			},
			"dns_servers": schema.ListAttribute{
				MarkdownDescription: "IPv4 addresses of the DNS servers that servers in this VPC use.",
				Computed:            true,
				ElementType:         types.StringType,
				PlanModifiers:       []planmodifier.List{listplanmodifier.UseStateForUnknown()},
			},
			"search_domain": schema.StringAttribute{
				MarkdownDescription: "DNS search domain that servers in this VPC use, if one is set.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"created_at": schema.StringAttribute{
				MarkdownDescription: "When the VPC was created, as an RFC 3339 timestamp.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
		},
	}
}

func (r *vpcResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = dataFromProvider(req.ProviderData, &resp.Diagnostics)
}

func (r *vpcResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan vpcModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// nil params: the transport stamps one Idempotency-Key and reuses it on retries.
	body := cloudafrica.PublicVpcCreateRequest{Name: plan.Name.ValueString()}
	if !plan.Description.IsNull() {
		body.Description = plan.Description.ValueStringPointer()
	}
	res, err := r.client.API.CreateVpcWithResponse(ctx, nil, body)
	if err == nil {
		err = cloudafrica.CheckResponse(res.HTTPResponse, res.Body)
	}
	if err != nil {
		if unknownOutcome(err) {
			resp.Diagnostics.AddError("Creating VPC: could not confirm the result", err.Error()+
				"\n\nApplying again may create a second VPC. Look for it in the portal first.")
			return
		}
		r.client.addAPIError(&resp.Diagnostics, "Creating VPC", err)
		return
	}
	if res.JSON201 == nil {
		resp.Diagnostics.AddError("Creating VPC: empty response", "The API created the VPC but returned no details for it.")
		return
	}

	plan.setFromAPI(res.JSON201)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *vpcResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state vpcModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	dto, err := getVPC(ctx, r.client.Client, state.ID.ValueString())
	if cloudafrica.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		r.client.addAPIError(&resp.Diagnostics, "Reading VPC", err)
		return
	}

	state.setFromAPI(dto)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *vpcResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state vpcModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	id := state.ID.ValueString()
	if plan.Name.Equal(state.Name) {
		// Nothing the API can change: refresh computed attributes only.
		dto, err := getVPC(ctx, r.client.Client, id)
		if err != nil {
			r.client.addAPIError(&resp.Diagnostics, "Reading VPC", err)
			return
		}
		plan.setFromAPI(dto)
		resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
		return
	}

	res, err := r.client.API.UpdateVpcWithResponse(ctx, id,
		cloudafrica.PublicVpcRenameRequest{Name: plan.Name.ValueString()})
	if err == nil {
		err = cloudafrica.CheckResponse(res.HTTPResponse, res.Body)
	}
	if err != nil {
		r.client.addWriteError(&resp.Diagnostics, "Renaming VPC", &writeError{err: err})
		return
	}
	if res.JSON200 == nil {
		resp.Diagnostics.AddError("Renaming VPC: empty response", "The API renamed the VPC but returned no details for it.")
		return
	}

	plan.setFromAPI(res.JSON200)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *vpcResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state vpcModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	id := state.ID.ValueString()
	res, err := r.client.API.DeleteVpcWithResponse(ctx, id)
	if err == nil {
		err = cloudafrica.CheckResponse(res.HTTPResponse, res.Body)
	}
	if err == nil {
		return
	}
	if !cloudafrica.IsNotFound(err) {
		r.client.addWriteError(&resp.Diagnostics, "Deleting VPC", &writeError{err: err})
		return
	}

	// A 404 on delete does not prove the VPC is gone, so ask again.
	_, err = getVPC(ctx, r.client.Client, id)
	switch {
	case cloudafrica.IsNotFound(err):
		return
	case err != nil:
		r.client.addAPIError(&resp.Diagnostics, "Deleting VPC", err)
	default:
		resp.Diagnostics.AddError("Deleting VPC: could not delete",
			"The platform could not delete VPC "+id+" right now, although it still exists. Try again.")
	}
}

func (r *vpcResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
