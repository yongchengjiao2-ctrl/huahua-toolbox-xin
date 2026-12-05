import { unzipSync } from "fflate";

const END_OF_CHAIN = 0xfffffffe;
const FREE_SECTOR = 0xffffffff;

function view(bytes) {
  return new DataView(bytes.buffer, bytes.byteOffset, bytes.byteLength);
}

function u16(bytes, offset) {
  if (offset < 0 || offset + 2 > bytes.length) throw new Error("Word 文件结构不完整。");
  return view(bytes).getUint16(offset, true);
}

function u32(bytes, offset) {
  if (offset < 0 || offset + 4 > bytes.length) throw new Error("Word 文件结构不完整。");
  return view(bytes).getUint32(offset, true);
}

function concat(chunks, size) {
  const length = size ?? chunks.reduce((sum, chunk) => sum + chunk.length, 0);
  const output = new Uint8Array(length);
  let offset = 0;
  for (const chunk of chunks) {
    if (offset >= length) break;
    output.set(chunk.subarray(0, length - offset), offset);
    offset += Math.min(chunk.length, length - offset);
  }
  return output;
}

function decodeXml(text) {
  return text.replace(/&(?:#x([0-9a-f]+)|#(\d+)|amp|lt|gt|quot|apos);/gi, (entity, hex, decimal) => {
    if (hex) return String.fromCodePoint(parseInt(hex, 16));
    if (decimal) return String.fromCodePoint(parseInt(decimal, 10));
    return { "&amp;": "&", "&lt;": "<", "&gt;": ">", "&quot;": '"', "&apos;": "'" }[entity.toLowerCase()] || entity;
  });
}

function extractDocx(bytes) {
  let files;
  try {
    files = unzipSync(bytes);
  } catch (_) {
    throw new Error("无法解压 .docx 文件，请确认文件没有损坏或加密。");
  }
  const documentXml = files["word/document.xml"];
  if (!documentXml) throw new Error(".docx 中没有找到 Word 正文。");
  let xml = new TextDecoder("utf-8").decode(documentXml);
  xml = xml.replace(/<w:del\b[\s\S]*?<\/w:del>/gi, "");
  xml = xml.replace(/<w:moveFrom\b[\s\S]*?<\/w:moveFrom>/gi, "");
  xml = xml.replace(/<w:p\b[^>]*>[\s\S]*?<\/w:p>/gi, (paragraph) => {
    const paragraphProperties = paragraph.match(/<w:pPr\b[^>]*>[\s\S]*?<\/w:pPr>/i)?.[0] || "";
    const paragraphHidden = paragraphProperties.match(/<w:(?:vanish|webHidden|specVanish)\b[^>]*\/?\s*>/i)?.[0];
    if (paragraphHidden && !/w:val\s*=\s*["'](?:0|false|off)["']/i.test(paragraphHidden)) return "";
    return paragraph.replace(/<w:r\b[^>]*>[\s\S]*?<\/w:r>/gi, (run) => {
      const runProperties = run.match(/<w:rPr\b[^>]*>[\s\S]*?<\/w:rPr>/i)?.[0] || "";
      const hidden = runProperties.match(/<w:(?:vanish|webHidden|specVanish)\b[^>]*\/?\s*>/i)?.[0];
      return hidden && !/w:val\s*=\s*["'](?:0|false|off)["']/i.test(hidden) ? "" : run;
    });
  });
  xml = xml.replace(/<w:tab\b[^>]*\/?\s*>/gi, "\t");
  xml = xml.replace(/<w:(?:br|cr)\b[^>]*\/?\s*>/gi, "\n");
  xml = xml.replace(/<\/w:p\s*>/gi, "\n");
  xml = xml.replace(/<[^>]+>/g, "");
  return decodeXml(xml).replace(/\u00a0/g, " ").replace(/\n{3,}/g, "\n\n").trim();
}

function sectorBytes(file, sectorId, sectorSize) {
  const start = (sectorId + 1) * sectorSize;
  if (sectorId < 0 || start < 0 || start + sectorSize > file.length) throw new Error("Word OLE 扇区越界。");
  return file.subarray(start, start + sectorSize);
}

function chainIds(startSector, fat, maximum = 1000000) {
  const ids = [];
  const seen = new Set();
  let current = startSector >>> 0;
  while (current !== END_OF_CHAIN && current !== FREE_SECTOR) {
    if (current >= fat.length || seen.has(current) || ids.length >= maximum) throw new Error("Word OLE 扇区链损坏。");
    seen.add(current);
    ids.push(current);
    current = fat[current] >>> 0;
  }
  return ids;
}

function readRegularChain(file, startSector, fat, sectorSize, size) {
  const ids = chainIds(startSector, fat);
  const chunks = ids.map((id) => sectorBytes(file, id, sectorSize));
  const total = size === undefined ? chunks.length * sectorSize : Math.min(Number(size), chunks.length * sectorSize);
  return concat(chunks, total);
}

function parseDirectory(bytes) {
  const entries = [];
  for (let offset = 0; offset + 128 <= bytes.length; offset += 128) {
    const nameLength = u16(bytes, offset + 64);
    const type = bytes[offset + 66];
    if (!type || nameLength < 2 || nameLength > 64) continue;
    const nameBytes = bytes.subarray(offset, offset + nameLength - 2);
    const name = new TextDecoder("utf-16le").decode(nameBytes).replace(/\0/g, "");
    const sizeLow = u32(bytes, offset + 120);
    const sizeHigh = u32(bytes, offset + 124);
    entries.push({
      name,
      type,
      startSector: u32(bytes, offset + 116),
      size: sizeLow + sizeHigh * 0x100000000
    });
  }
  return entries;
}

function cleanDocText(text) {
  const replacements = { "\x02": "", "\x05": "", "\x07": "\t", "\x08": "", "\x0a": "\n", "\x0b": "\n", "\x0c": "\n", "\x0d": "\n", "\x1f": "" };
  let output = text.replace(/[\x02\x05\x07\x08\x0a\x0b\x0c\x0d\x1f]/g, (char) => replacements[char]);
  let changed = true;
  while (changed) {
    changed = false;
    output = output.replace(/(?:\x13[^\x13\x14\x15]*\x14?([^\x13\x14\x15]*)\x15)/g, (_, visible) => {
      changed = true;
      return visible;
    });
  }
  return output.replace(/[\x00-\x06]/g, "").replace(/\n{3,}/g, "\n\n").trim();
}

function extractDoc(file) {
  if (file.length < 512 || u32(file, 0) !== 0xe011cfd0 || u32(file, 4) !== 0xe11ab1a1) {
    throw new Error("这不是有效的旧版 .doc 文件。");
  }
  const sectorSize = 2 ** u16(file, 30);
  const miniSectorSize = 2 ** u16(file, 32);
  const fatSectorCount = u32(file, 44);
  const firstDirectorySector = u32(file, 48);
  const miniStreamCutoff = u32(file, 56);
  const firstMiniFatSector = u32(file, 60);
  const miniFatSectorCount = u32(file, 64);
  const firstDifatSector = u32(file, 68);
  const difatSectorCount = u32(file, 72);

  const fatSectorIds = [];
  for (let index = 0; index < 109; index += 1) {
    const id = u32(file, 76 + index * 4);
    if (id !== FREE_SECTOR) fatSectorIds.push(id);
  }
  let difatSector = firstDifatSector;
  for (let index = 0; index < difatSectorCount && difatSector !== END_OF_CHAIN; index += 1) {
    const bytes = sectorBytes(file, difatSector, sectorSize);
    const count = sectorSize / 4 - 1;
    for (let item = 0; item < count; item += 1) {
      const id = u32(bytes, item * 4);
      if (id !== FREE_SECTOR) fatSectorIds.push(id);
    }
    difatSector = u32(bytes, sectorSize - 4);
  }
  if (fatSectorIds.length < fatSectorCount) throw new Error("Word OLE FAT 不完整。");

  const fatValues = [];
  for (const id of fatSectorIds.slice(0, fatSectorCount)) {
    const bytes = sectorBytes(file, id, sectorSize);
    for (let offset = 0; offset < bytes.length; offset += 4) fatValues.push(u32(bytes, offset));
  }
  const fat = Uint32Array.from(fatValues);
  const directoryBytes = readRegularChain(file, firstDirectorySector, fat, sectorSize);
  const entries = parseDirectory(directoryBytes);
  const root = entries.find((entry) => entry.type === 5);
  if (!root) throw new Error("Word OLE 根目录缺失。");

  let miniFat = new Uint32Array();
  let miniStream = new Uint8Array();
  if (miniFatSectorCount && firstMiniFatSector !== END_OF_CHAIN) {
    const miniFatBytes = readRegularChain(file, firstMiniFatSector, fat, sectorSize, miniFatSectorCount * sectorSize);
    const values = [];
    for (let offset = 0; offset + 4 <= miniFatBytes.length; offset += 4) values.push(u32(miniFatBytes, offset));
    miniFat = Uint32Array.from(values);
    miniStream = readRegularChain(file, root.startSector, fat, sectorSize, root.size);
  }

  const readEntry = (entry) => {
    if (entry.size < miniStreamCutoff && entry.type === 2) {
      const ids = chainIds(entry.startSector, miniFat);
      return concat(ids.map((id) => miniStream.subarray(id * miniSectorSize, (id + 1) * miniSectorSize)), entry.size);
    }
    return readRegularChain(file, entry.startSector, fat, sectorSize, entry.size);
  };
  const wordEntry = entries.find((entry) => entry.name === "WordDocument");
  if (!wordEntry) throw new Error(".doc 中没有找到 WordDocument 正文流。");
  const word = readEntry(wordEntry);
  if (u16(word, 0) !== 0xa5ec) throw new Error(".doc 的 Word 正文标识无效。");
  const flags = u16(word, 10);
  if (flags & 0x0100) throw new Error("暂不支持加密的 .doc 文件，请先在 Word 中解除密码。");
  const tableName = flags & 0x0200 ? "1Table" : "0Table";
  const tableEntry = entries.find((entry) => entry.name === tableName);
  if (!tableEntry) throw new Error(`.doc 中没有找到 ${tableName} 数据流。`);
  const table = readEntry(tableEntry);
  const ccpText = u32(word, 0x4c);
  let position = u32(word, 0x1a2);
  while (table[position] === 1) position += 3 + u16(table, position + 1);
  if (table[position] !== 2) throw new Error(".doc 的文字片段表损坏。");
  position += 1;
  const pieceTableSize = u32(table, position);
  position += 4;
  const pieceCount = Math.floor((pieceTableSize - 4) / 12);
  if (!Number.isInteger(pieceCount) || pieceCount <= 0) throw new Error(".doc 中没有可读取的文字片段。");
  const parts = [];
  for (let index = 0; index < pieceCount; index += 1) {
    const startCp = u32(table, position + index * 4);
    const endCp = u32(table, position + (index + 1) * 4);
    const pcdOffset = position + (pieceCount + 1) * 4 + index * 8 + 2;
    const rawFilePosition = u32(table, pcdOffset);
    const compressed = (rawFilePosition & 0x40000000) !== 0;
    const filePosition = compressed ? (rawFilePosition & 0x3fffffff) / 2 : rawFilePosition;
    const charCount = endCp - startCp;
    const byteCount = charCount * (compressed ? 1 : 2);
    const bytes = word.subarray(filePosition, filePosition + byteCount);
    parts.push(new TextDecoder(compressed ? "windows-1252" : "utf-16le").decode(bytes));
  }
  return cleanDocText(parts.join("").slice(0, ccpText));
}

async function extract(arrayBuffer) {
  const bytes = arrayBuffer instanceof Uint8Array ? arrayBuffer : new Uint8Array(arrayBuffer);
  if (bytes.length >= 4 && bytes[0] === 0x50 && bytes[1] === 0x4b) return extractDocx(bytes);
  if (bytes.length >= 8 && u32(bytes, 0) === 0xe011cfd0) return extractDoc(bytes);
  throw new Error("无法识别此 Word 文件，请确认扩展名和文件内容一致。");
}

export { extract };
