// SPDX-License-Identifier: Unlicense OR MIT

package liquidglass

import _ "embed"

// Embedded GPU shader sources for all Santokki graphics backends.
var (
	//go:embed shaders/liquid_glass_vk.frag
	ShaderVulkanGLSL string

	//go:embed shaders/liquid_glass_gles.frag
	ShaderOpenGLESGLSL string

	//go:embed shaders/liquid_glass.metal
	ShaderMetalMSL string

	//go:embed shaders/liquid_glass.hlsl
	ShaderD3D11HLSL string

	//go:embed shaders/dual_kawase_vk.frag
	ShaderDualKawaseVulkanGLSL string
)
