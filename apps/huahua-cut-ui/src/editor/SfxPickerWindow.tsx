// Decode a bounded source window without downloading a long PCM recording.
export async function readWindow(url: string, second: number, signal: AbortSignal, ctx: AudioContext) {
  async function bytes(first: number, last: number) {
    const response = await fetch(url, { signal, headers: { Range: `bytes=${first}-${last}` } });
    if (response.status !== 206 || !response.headers.get("Content-Range")?.startsWith(`bytes ${first}-`)) {
      await response.body?.cancel();
      throw new RangeError();
    }
    return new Uint8Array(await response.arrayBuffer());
  }
  const header = await bytes(0, 65535);
  const view = new DataView(header.buffer);
  const code = (i: number) => view.getUint32(i);
  const u32 = (i: number) => view.getUint32(i, true);
  if (code(0) !== 0x52494646 || code(8) !== 0x57415645) throw new RangeError();
  let rate = 0;
  for (let i = 12; i + 8 <= header.length;) {
    const size = u32(i + 4);
    if (code(i) === 0x666d7420) {
      if (![1, 3, 65534].includes(view.getUint16(i + 8, true))) throw new RangeError();
      rate = u32(i + 16);
    }
    if (code(i) === 0x64617461 && rate) {
      const total = size / rate;
      const start = Math.min(Math.max(0, Math.floor(second)), Math.max(0, Math.ceil(total) - 1));
      const count = Math.min(size - start * rate, 30 * rate);
      if (count <= 0 || count > 32 * 1024 * 1024) throw new RangeError();
      const first = i + 8 + start * rate;
      const part = await bytes(first, first + count - 1);
      if (part.length !== count) throw new Error("音频数据不完整");
      const wav = new Uint8Array(i + 8 + count);
      wav.set(header.subarray(0, i + 8));
      wav.set(part, i + 8);
      const output = new DataView(wav.buffer);
      output.setUint32(4, wav.length - 8, true);
      output.setUint32(i + 4, count, true);
      return { buffer: await ctx.decodeAudioData(wav.buffer), start, total };
    }
    i += 8 + size + size % 2;
  }
  throw new RangeError();
}
