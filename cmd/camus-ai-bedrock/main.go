// Command camus-ai-bedrock is a plugin of Camus (see package github.com/camus-cms/camus/plugin) that is the provider of
// the AI service of the editorial server for Amazon Bedrock: it answers the requests of the AI assistance through the
// Converse API of Bedrock, which speaks to every model there the same way (Anthropic's Claude, Amazon Nova, Meta's
// Llama, Mistral and the others a region offers). The tools of a request (plugin.AIRequest.Tools) go to Bedrock as its
// tool configuration, which the models that use tools call. The configuration of the server names it as its provider
// (ai.plugin).
//
// It signs in as AWS programs do, through the default chain of the AWS SDK: the role of the pod (IRSA, EKS Pod
// Identity), of the task (ECS) or of the instance (EC2), a profile of ~/.aws (AWS_PROFILE), or keys in the environment.
// The plugin sees only the environment the server passes on: give it the variables of AWS with pass_env: ["AWS_*"],
// the region among them (AWS_REGION). In its sandbox it reads the token of the role of a pod and a profile only where
// sandbox.read names them.
//
// The environment of the plugin, besides that of AWS:
//
//	BEDROCK_MODEL         the model for texts: a model ID or an inference profile (required)
//	BEDROCK_VISION_MODEL  the model for images; without it the model for texts looks at them where BEDROCK_VISION is
//	                      true
//	BEDROCK_VISION        true: the model for texts can look at images
//	BEDROCK_MAX_TOKENS    how long an answer may be, in tokens (default 4096)
//	BEDROCK_SERVICE_TIER  the tier that serves the requests: default, priority (quicker, dearer), flex (cheaper,
//	                      slower when Bedrock is busy) or reserved; none: Bedrock's default. Not every model has every
//	                      tier.
//	BEDROCK_ENDPOINT      another address of the service (a VPC endpoint)
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	awshttp "github.com/aws/aws-sdk-go-v2/aws/transport/http"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/bedrockruntime"
	"github.com/aws/aws-sdk-go-v2/service/bedrockruntime/document"
	"github.com/aws/aws-sdk-go-v2/service/bedrockruntime/types"
	"github.com/aws/smithy-go"

	"github.com/camus-cms/camus/plugin"
)

// version is the version of the plugin.
const version = "1.0.0"

func main() {
	bedrock, err := newProvider(context.Background(), os.Getenv)
	if err != nil {
		fmt.Fprintln(os.Stderr, "camus-ai-bedrock:", err)
		os.Exit(2)
	}
	plugin.Serve(bedrock.plugin())
}

// settings are what the environment says.
type settings struct {
	model, visionModel string
	maxTokens          int32
	tier               types.ServiceTierType // "": none asked for
}

type provider struct {
	conf   settings
	client *bedrockruntime.Client
	// network are the hosts it reaches (plugin.Manifest.Network): Bedrock, and the service of tokens of AWS where
	// the environment names the token of the role of a pod.
	network []string
}

// newProvider reads the settings from the environment (getenv) and makes the client of Bedrock, which takes what it
// needs of AWS from the environment of the process.
// throughTheProxy is the client of the SDK: in the sandbox of Camus every request goes through its proxy, those to the
// loopback as well (a server of credentials at AWS_CONTAINER_CREDENTIALS_FULL_URI, an endpoint on the same machine),
// which the SDK would otherwise send past it.
func throughTheProxy() *awshttp.BuildableClient {
	return awshttp.NewBuildableClient().WithTransportOptions(func(tr *http.Transport) { tr.Proxy = plugin.Proxy })
}

func newProvider(ctx context.Context, getenv func(string) string) (*provider, error) {
	conf := settings{model: strings.TrimSpace(getenv("BEDROCK_MODEL")), maxTokens: 4096}
	if conf.model == "" {
		return nil, errors.New("BEDROCK_MODEL: which model answers? (a model ID or an inference profile)")
	}
	switch vision := strings.TrimSpace(getenv("BEDROCK_VISION")); {
	case getenv("BEDROCK_VISION_MODEL") != "":
		conf.visionModel = strings.TrimSpace(getenv("BEDROCK_VISION_MODEL"))
	case vision == "true":
		conf.visionModel = conf.model
	case vision != "" && vision != "false":
		return nil, fmt.Errorf("BEDROCK_VISION: %q is neither true nor false", vision)
	}
	if text := strings.TrimSpace(getenv("BEDROCK_MAX_TOKENS")); text != "" {
		n, err := strconv.ParseInt(text, 10, 32)
		if err != nil || n < 1 {
			return nil, fmt.Errorf("BEDROCK_MAX_TOKENS: %q is no positive number", text)
		}
		conf.maxTokens = int32(n)
	}
	if tier := types.ServiceTierType(strings.TrimSpace(getenv("BEDROCK_SERVICE_TIER"))); tier != "" {
		if !slices.Contains(tier.Values(), tier) {
			return nil, fmt.Errorf("BEDROCK_SERVICE_TIER: %q is none of the tiers of Bedrock (%s)", tier,
				joinTiers(tier.Values()))
		}
		conf.tier = tier
	}
	cfg, err := config.LoadDefaultConfig(ctx, config.WithHTTPClient(throughTheProxy()))
	if err != nil {
		return nil, fmt.Errorf("the configuration of AWS: %w", err)
	}
	if cfg.Region == "" {
		return nil, errors.New("which AWS region? (pass AWS_REGION on from the server with pass_env, or set it in env)")
	}
	endpoint := strings.TrimSpace(getenv("BEDROCK_ENDPOINT"))
	client := bedrockruntime.NewFromConfig(cfg, func(o *bedrockruntime.Options) {
		if endpoint != "" {
			o.BaseEndpoint = aws.String(endpoint)
		}
	})
	network := []string{"bedrock-runtime." + cfg.Region + ".amazonaws.com"}
	if endpoint != "" {
		network = []string{plugin.HostOf(endpoint)}
	}
	if getenv("AWS_WEB_IDENTITY_TOKEN_FILE") != "" {
		// the role of a pod (IRSA): the service of tokens of the region turns its token into credentials
		network = append(network, "sts."+cfg.Region+".amazonaws.com")
	}
	return &provider{conf: conf, client: client, network: network}, nil
}

// plugin is the plugin that answers with the provider.
func (p *provider) plugin() *plugin.Plugin {
	return &plugin.Plugin{
		Manifest: plugin.Manifest{
			API: plugin.APIVersion, ID: "bedrock", Version: version, Title: "Amazon Bedrock",
			Description: description,
			Network:     p.network,
			AI:          &plugin.AIProvider{Model: p.conf.model, Vision: p.conf.visionModel != ""},
			Translations: map[string]map[string]string{"de": {
				description: "Die KI-Unterstützung über Amazon Bedrock, mit den Modellen, die eine Region anbietet.",
			}},
		},
		AIComplete: func(ctx context.Context, req plugin.AIRequest) (plugin.AIResponse, error) {
			return value(p.Complete(ctx, req))
		},
		AIStream: func(ctx context.Context, req plugin.AIRequest, emit func(string) error) (plugin.AIResponse, error) {
			return value(p.Stream(ctx, req, emit))
		},
	}
}

const description = "The AI assistance through Amazon Bedrock, with the models a region offers."

// joinTiers names the tiers for an error.
func joinTiers(tiers []types.ServiceTierType) string {
	names := make([]string, len(tiers))
	for i, tier := range tiers {
		names[i] = string(tier)
	}
	return strings.Join(names, ", ")
}

// serviceTier is the tier a request asks for, if the settings name one: Bedrock serves it in that tier, or refuses it
// where the model has none such (ValidationException).
func (p *provider) serviceTier() *types.ServiceTier {
	if p.conf.tier == "" {
		return nil
	}
	return &types.ServiceTier{Type: p.conf.tier}
}

// tierOf is the name of the tier an answer says served it.
func tierOf(tier *types.ServiceTier) string {
	if tier == nil {
		return ""
	}
	return string(tier.Type)
}

// value is the response resp points to, as package plugin wants it.
func value(resp *plugin.AIResponse, err error) (plugin.AIResponse, error) {
	if err != nil {
		return plugin.AIResponse{}, err
	}
	return *resp, nil
}

// conversation is a request as the Converse API has it: the instructions apart, the messages taking turns, and the
// tools (nil for none).
type conversation struct {
	model     string
	system    []types.SystemContentBlock
	messages  []types.Message
	inference *types.InferenceConfiguration
	tools     *types.ToolConfiguration
}

// jsonOnly is what a request for JSON adds to the instructions: the Converse API has no mode for an object of any
// shape, and a model that writes a code block around it is understood as well (see ai.jsonObject).
const jsonOnly = "Answer with the JSON object alone: no code block, no other text."

func (p *provider) conversation(req plugin.AIRequest) (*bedrockruntime.Client, *conversation, error) {
	conf, client := p.conf, p.client
	talk := &conversation{
		model: conf.model, inference: &types.InferenceConfiguration{MaxTokens: aws.Int32(conf.maxTokens)},
	}
	if req.Temperature != nil {
		talk.inference.Temperature = aws.Float32(float32(*req.Temperature))
	}
	if req.HasImage() {
		if conf.visionModel == "" {
			return nil, nil, plugin.Permanent(errors.New("no model that can look at images is configured " +
				"(BEDROCK_VISION_MODEL)"))
		}
		talk.model = conf.visionModel
	}
	for _, message := range req.Messages {
		if message.Role == plugin.AIRoleSystem {
			for _, part := range message.Parts {
				talk.system = append(talk.system, &types.SystemContentBlockMemberText{Value: part.Text})
			}
			continue
		}
		content, err := contentOf(message)
		if err != nil {
			return nil, nil, err
		}
		role := types.ConversationRoleUser // the results of tools as well
		if message.Role == plugin.AIRoleAssistant {
			role = types.ConversationRoleAssistant
		}
		// the messages take turns: two of the same side in a row are one
		if last := len(talk.messages) - 1; last >= 0 && talk.messages[last].Role == role {
			talk.messages[last].Content = append(talk.messages[last].Content, content...)
			continue
		}
		talk.messages = append(talk.messages, types.Message{Role: role, Content: content})
	}
	if req.JSON {
		talk.system = append(talk.system, &types.SystemContentBlockMemberText{Value: jsonOnly})
	}
	if len(req.Tools) > 0 {
		talk.tools = &types.ToolConfiguration{}
		for _, tool := range req.Tools {
			schema, err := jsonValue(tool.Schema, map[string]any{"type": "object"})
			if err != nil {
				return nil, nil, fmt.Errorf("the schema of the tool %s: %w", tool.Name, err)
			}
			spec := types.ToolSpecification{
				Name:        aws.String(tool.Name),
				InputSchema: &types.ToolInputSchemaMemberJson{Value: document.NewLazyDocument(schema)},
			}
			if tool.Description != "" {
				spec.Description = aws.String(tool.Description)
			}
			talk.tools.Tools = append(talk.tools.Tools, &types.ToolMemberToolSpec{Value: spec})
		}
	}
	return client, talk, nil
}

// jsonValue is the value of a JSON text, as a document of the SDK takes it; empty, it is fallback.
func jsonValue(text json.RawMessage, fallback any) (any, error) {
	if len(strings.TrimSpace(string(text))) == 0 {
		return fallback, nil
	}
	var value any
	err := json.Unmarshal(text, &value)
	return value, err
}

// imageFormats are the formats of images the Converse API takes, by their media type.
var imageFormats = map[string]types.ImageFormat{
	"image/jpeg": types.ImageFormatJpeg, "image/png": types.ImageFormatPng,
	"image/gif": types.ImageFormatGif, "image/webp": types.ImageFormatWebp,
}

// contentOf is the content of a message as the Converse API has it: its texts, images, calls of tools and their
// results. A failed call says so before what it says: the status of a result is for some models only. A blank text
// beside a call is left out, which Bedrock refuses.
func contentOf(message plugin.AIMessage) ([]types.ContentBlock, error) {
	content := make([]types.ContentBlock, 0, len(message.Parts))
	calls := slices.ContainsFunc(message.Parts, func(part plugin.AIPart) bool { return part.Call != nil })
	for _, part := range message.Parts {
		switch {
		case part.Call != nil:
			arguments, err := jsonValue(part.Call.Arguments, map[string]any{})
			if err != nil {
				arguments = map[string]any{} // what was no JSON, and the tool refused
			}
			content = append(content, &types.ContentBlockMemberToolUse{Value: types.ToolUseBlock{
				ToolUseId: aws.String(part.Call.ID), Name: aws.String(part.Call.Name),
				Input: document.NewLazyDocument(arguments),
			}})
			continue
		case part.Result != nil:
			text := part.Result.Text
			if part.Result.Error {
				text = "Error: " + text
			}
			if strings.TrimSpace(text) == "" {
				text = "(nothing)"
			}
			content = append(content, &types.ContentBlockMemberToolResult{Value: types.ToolResultBlock{
				ToolUseId: aws.String(part.Result.ID),
				Content:   []types.ToolResultContentBlock{&types.ToolResultContentBlockMemberText{Value: text}},
			}})
			continue
		case part.Image == nil:
			if calls && strings.TrimSpace(part.Text) == "" {
				continue
			}
			content = append(content, &types.ContentBlockMemberText{Value: part.Text})
			continue
		}
		format, ok := imageFormats[part.Image.MIME]
		if !ok {
			return nil, fmt.Errorf("an image of the type %s cannot be shown to the model", part.Image.MIME)
		}
		content = append(content, &types.ContentBlockMemberImage{Value: types.ImageBlock{
			Format: format, Source: &types.ImageSourceMemberBytes{Value: part.Image.Data},
		}})
	}
	return content, nil
}

var errLength = errors.New("the answer was cut off: it is longer than the model may write (max_tokens)")

func (p *provider) Complete(ctx context.Context, req plugin.AIRequest) (*plugin.AIResponse, error) {
	client, talk, err := p.conversation(req)
	if err != nil {
		return nil, err
	}
	out, err := client.Converse(ctx, &bedrockruntime.ConverseInput{
		ModelId: aws.String(talk.model), System: talk.system, Messages: talk.messages, InferenceConfig: talk.inference,
		ToolConfig: talk.tools, ServiceTier: p.serviceTier(),
	})
	if err != nil {
		return nil, readable(err)
	}
	if out.StopReason == types.StopReasonMaxTokens {
		return nil, errLength
	}
	message, ok := out.Output.(*types.ConverseOutputMemberMessage)
	if !ok {
		return nil, errors.New("the answer holds no message")
	}
	var text strings.Builder
	var calls []plugin.AICall
	for _, block := range message.Value.Content {
		switch block := block.(type) {
		case *types.ContentBlockMemberText: // not what a model thinks before it answers
			text.WriteString(block.Value)
		case *types.ContentBlockMemberToolUse:
			arguments := []byte("{}")
			if block.Value.Input != nil {
				if data, err := block.Value.Input.MarshalSmithyDocument(); err == nil {
					arguments = data
				}
			}
			calls = append(calls, plugin.AICall{
				ID: aws.ToString(block.Value.ToolUseId), Name: aws.ToString(block.Value.Name), Arguments: arguments,
			})
		}
	}
	return &plugin.AIResponse{
		Text: text.String(), Calls: calls, Model: talk.model, Tier: tierOf(out.ServiceTier), Usage: usageOf(out.Usage),
	}, nil
}

// streamedCall is a call of a tool as a streamed answer brings it: its ID and name at the start of its block, its
// arguments in pieces after.
type streamedCall struct {
	id, name  string
	arguments strings.Builder
}

// callsOf are the calls of a streamed answer in the order of their blocks.
func callsOf(blocks map[int32]*streamedCall) []plugin.AICall {
	indexes := make([]int32, 0, len(blocks))
	for index := range blocks {
		indexes = append(indexes, index)
	}
	slices.Sort(indexes)
	var calls []plugin.AICall
	for _, index := range indexes {
		block := blocks[index]
		arguments := strings.TrimSpace(block.arguments.String())
		if arguments == "" {
			arguments = "{}"
		}
		call := plugin.AICall{ID: block.id, Name: block.name, Arguments: json.RawMessage(arguments)}
		if !json.Valid(call.Arguments) {
			call.Arguments, _ = json.Marshal(arguments)
		}
		calls = append(calls, call)
	}
	return calls
}

func (p *provider) Stream(
	ctx context.Context, req plugin.AIRequest, emit func(delta string) error,
) (*plugin.AIResponse, error) {
	client, talk, err := p.conversation(req)
	if err != nil {
		return nil, err
	}
	out, err := client.ConverseStream(ctx, &bedrockruntime.ConverseStreamInput{
		ModelId: aws.String(talk.model), System: talk.system, Messages: talk.messages, InferenceConfig: talk.inference,
		ToolConfig: talk.tools, ServiceTier: p.serviceTier(),
	})
	if err != nil {
		return nil, readable(err)
	}
	stream := out.GetStream()
	defer stream.Close()
	resp := &plugin.AIResponse{Model: talk.model}
	calls := map[int32]*streamedCall{} // by the index of their block
	for event := range stream.Events() {
		switch event := event.(type) {
		case *types.ConverseStreamOutputMemberContentBlockStart:
			if start, ok := event.Value.Start.(*types.ContentBlockStartMemberToolUse); ok {
				calls[aws.ToInt32(event.Value.ContentBlockIndex)] = &streamedCall{
					id: aws.ToString(start.Value.ToolUseId), name: aws.ToString(start.Value.Name),
				}
			}
		case *types.ConverseStreamOutputMemberContentBlockDelta:
			switch delta := event.Value.Delta.(type) {
			case *types.ContentBlockDeltaMemberText:
				if delta.Value == "" {
					continue
				}
				if err := emit(delta.Value); err != nil {
					return nil, err
				}
			case *types.ContentBlockDeltaMemberToolUse:
				if call := calls[aws.ToInt32(event.Value.ContentBlockIndex)]; call != nil {
					call.arguments.WriteString(aws.ToString(delta.Value.Input))
				}
			}
		case *types.ConverseStreamOutputMemberMessageStop:
			if event.Value.StopReason == types.StopReasonMaxTokens {
				return nil, errLength
			}
		case *types.ConverseStreamOutputMemberMetadata:
			resp.Usage, resp.Tier = usageOf(event.Value.Usage), tierOf(event.Value.ServiceTier)
		}
	}
	if err := stream.Err(); err != nil {
		return nil, readable(err)
	}
	resp.Calls = callsOf(calls)
	return resp, nil
}

func usageOf(usage *types.TokenUsage) plugin.AIUsage {
	if usage == nil {
		return plugin.AIUsage{}
	}
	return plugin.AIUsage{Input: int(aws.ToInt32(usage.InputTokens)), Output: int(aws.ToInt32(usage.OutputTokens))}
}

// readable says what went wrong as the service says it ("AccessDeniedException: You don't have access to the model
// …"), without the request ID and status the SDK puts around it.
func readable(err error) error {
	var apiErr smithy.APIError
	if errors.As(err, &apiErr) {
		return fmt.Errorf("%s: %s", apiErr.ErrorCode(), apiErr.ErrorMessage())
	}
	return err
}
