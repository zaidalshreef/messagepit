# PNG thumbnail orientation

The existing thumbnail workflow now applies a PNG `eXIf` orientation using the same transforms as JPEG. PNG stores the TIFF metadata block without a JPEG Exif prefix, as described by the [PNG specification](https://www.w3.org/TR/png/). This affects only generated thumbnails; original attachment bytes remain unchanged. The first/default animation frame and the existing 20-million-pixel limit still apply.

The metadata reader checks the chunk length and CRC, reads at most 65,535 bytes of Exif data and inspects at most 4,096 chunks. It uses only the first Exif chunk and the first orientation entry. For a decodable PNG, unsupported or malformed Exif leaves the image unrotated; a broken PNG chunk or CRC can instead produce the existing blank placeholder. Other non-JPEG orientation formats and TIFF thumbnail decoding remain unsupported.

- **FAIL, then PASS:** the focused PNG test initially returned no orientation. The rerun checks all eight orientations with both TIFF byte orders and a generated thumbnail with distinct color regions.
- Focused race checks cover corrupt CRCs, truncated and oversized metadata, chunk-count bounds, metadata after image data, duplicate chunks and existing JPEG orientation behavior. No image was sent to an external service.
- Review found the existing fuzz invariant assumed JPEG metadata; it was updated for PNG and its new PNG seed passed. Corrupt PNG CRC behavior was also checked against the blank placeholder.
- Browser verification, a full malicious-image audit and global concurrent thumbnail memory limits remain unverified.
