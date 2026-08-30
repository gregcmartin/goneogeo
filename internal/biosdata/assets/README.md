# Bundled firmware

`neopenbios.bin` is the only firmware image embedded in goneo.

- Project: [neogeodev/neopenbios](https://github.com/neogeodev/neopenbios)
- Revision: `2b28ff0f4adf296757467f179d70d0e64a847f29`
- License: ISC; see `neopenbios.LICENSE`
- Size: 131,072 bytes
- SHA-256: `7c54aa1d218be8985dd4f57f32441c04572f5bf548769721ee9e6a40985dfb98`

The image was built from the unmodified upstream source with its Makefile and GNU m68k tools. goneo generates its replacement fix-layer font and sprite shrink lookup at runtime, so no original Neo Geo system ROM is needed.

Do not place proprietary BIOS archives in this directory. Use goneo's runtime `-bios` option for a legally owned BIOS when compatibility testing requires one.
