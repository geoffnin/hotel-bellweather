shader_type canvas_item;
// The screen look: slight curvature, scanlines, vignette, mild chromatic
// aberration and a soft glow. strength 0 is a plain picture.

uniform float strength : hint_range(0.0, 1.0) = 0.6;
uniform float curvature : hint_range(0.0, 0.3) = 0.06;
uniform float scanline : hint_range(0.0, 1.0) = 0.3;
uniform float aberration : hint_range(0.0, 3.0) = 0.8;
uniform float glow : hint_range(0.0, 1.0) = 0.35;
uniform vec3 edge_color : source_color = vec3(0.02, 0.018, 0.014);

vec2 bend(vec2 uv) {
	vec2 c = uv * 2.0 - 1.0;
	c *= 1.0 + curvature * strength * dot(c.yx, c.yx);
	return c * 0.5 + 0.5;
}

void fragment() {
	vec2 uv = bend(UV);
	if (uv.x < 0.0 || uv.x > 1.0 || uv.y < 0.0 || uv.y > 1.0) {
		COLOR = vec4(edge_color, 1.0);
	} else {
		vec2 px = TEXTURE_PIXEL_SIZE;
		float ab = aberration * strength;
		vec3 col;
		col.r = texture(TEXTURE, uv + vec2(px.x * ab, 0.0)).r;
		col.g = texture(TEXTURE, uv).g;
		col.b = texture(TEXTURE, uv - vec2(px.x * ab, 0.0)).b;
		// Cheap glow: a small cross blur added back on top.
		vec3 blur = vec3(0.0);
		for (int i = 1; i <= 3; i++) {
			float d = float(i) * 1.5;
			blur += texture(TEXTURE, uv + vec2(px.x * d, 0.0)).rgb;
			blur += texture(TEXTURE, uv - vec2(px.x * d, 0.0)).rgb;
			blur += texture(TEXTURE, uv + vec2(0.0, px.y * d)).rgb;
			blur += texture(TEXTURE, uv - vec2(0.0, px.y * d)).rgb;
		}
		col += blur / 12.0 * glow * strength;
		// Scanlines on every other screen row.
		float line = 0.5 + 0.5 * cos(uv.y / px.y * 3.14159265);
		col *= 1.0 - scanline * strength * line * 0.5;
		// Vignette.
		vec2 v = uv * (1.0 - uv.yx);
		float vig = pow(clamp(v.x * v.y * 18.0, 0.0, 1.0), 0.25 * strength);
		col *= vig;
		COLOR = vec4(col, 1.0);
	}
}
