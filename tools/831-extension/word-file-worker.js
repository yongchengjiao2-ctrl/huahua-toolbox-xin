/* Run Word extraction away from the popup UI so large .doc/.docx files do not freeze it. */
importScripts("vendor/word-file-reader.js");

self.onmessage = async (event) => {
  const requestId = event.data?.requestId;
  try {
    const bytes = new Uint8Array(event.data.buffer);
    let text;
    try {
      text = await WordFileReader.extract(bytes);
    } catch (error) {
      if (!isDocx(bytes)) throw error;
      text = await extractDocxDocument(bytes);
    }
    self.postMessage({ requestId, ok: true, text });
  } catch (error) {
    self.postMessage({ requestId, ok: false, error: error?.message || String(error) });
  }
};

function isDocx(bytes) {
  return bytes.length >= 2 && bytes[0] === 0x50 && bytes[1] === 0x4b;
}

async function extractDocxDocument(bytes) {
  let offset = 0;
  const decoder = new TextDecoder("utf-8");
  while (offset + 30 <= bytes.length) {
    const signature = read32(bytes, offset);
    if (signature !== 0x04034b50) break;
    const method = read16(bytes, offset + 8);
    const compressedSize = read32(bytes, offset + 18);
    const nameLength = read16(bytes, offset + 26);
    const extraLength = read16(bytes, offset + 28);
    const nameStart = offset + 30;
    const name = decoder.decode(bytes.subarray(nameStart, nameStart + nameLength));
    const dataStart = nameStart + nameLength + extraLength;
    const dataEnd = dataStart + compressedSize;
    if (dataEnd > bytes.length) break;
    if (/(^|[\\/])word[\\/]document\.xml$/i.test(name)) {
      let raw = bytes.subarray(dataStart, dataEnd);
      if (method === 8) {
        const stream = new Blob([raw]).stream().pipeThrough(new DecompressionStream("deflate-raw"));
        raw = new Uint8Array(await new Response(stream).arrayBuffer());
      } else if (method !== 0) {
        throw new Error(".docx 使用了暂不支持的压缩格式。");
      }
      return xmlToText(decoder.decode(raw));
    }
    offset = dataEnd;
  }
  throw new Error(".docx 中没有找到 Word 正文，请确认文件未损坏或加密。");
}

function read16(bytes, offset) {
  return bytes[offset] | (bytes[offset + 1] << 8);
}

function read32(bytes, offset) {
  return (bytes[offset] | (bytes[offset + 1] << 8) | (bytes[offset + 2] << 16) | (bytes[offset + 3] << 24)) >>> 0;
}

function xmlToText(xml) {
  return xml
    .replace(/<w:del\b[\s\S]*?<\/w:del>/gi, "")
    .replace(/<w:moveFrom\b[\s\S]*?<\/w:moveFrom>/gi, "")
    .replace(/<w:tab\b[^>]*\/?\s*>/gi, "\t")
    .replace(/<w:(?:br|cr)\b[^>]*\/?\s*>/gi, "\n")
    .replace(/<\/w:p\s*>/gi, "\n")
    .replace(/<[^>]+>/g, "")
    .replace(/&amp;/g, "&").replace(/&lt;/g, "<").replace(/&gt;/g, ">").replace(/&quot;/g, '"').replace(/&apos;/g, "'")
    .replace(/\u00a0/g, " ").replace(/\n{3,}/g, "\n\n").trim();
}
