package mcp

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/extensions/skills"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	commerceSkillURI         = "skill://commerce-discovery/SKILL.md"
	commerceSkillDescription = "Find and compare products, prices, availability, and variants across Ecom providers."
)

//go:embed skills/commerce-discovery/SKILL.md
var commerceSkill string

func registerSkill(server *mcp.Server) error {
	server.AddResource(&mcp.Resource{URI: commerceSkillURI, Name: "commerce-discovery", Description: commerceSkillDescription, MIMEType: "text/markdown"},
		func(context.Context, *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
			return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{
				URI: commerceSkillURI, MIMEType: "text/markdown", Text: commerceSkill,
			}}}, nil
		})
	return skills.Add(server, []*skills.Skill{{
		URI:         commerceSkillURI,
		Frontmatter: skills.Frontmatter{"name": "commerce-discovery", "description": commerceSkillDescription},
		Resources: skills.StaticResources(&skills.Resource{
			URI: commerceSkillURI, Digest: fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(commerceSkill))), Size: int64(len(commerceSkill)),
		}),
	}}, nil)
}
