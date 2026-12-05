/* Browser-side OOXML report writer: explicit text cells prevent spreadsheet date/formula conversion. */
globalThis.EpisodeReport = (() => {
  const ns = 'http://schemas.openxmlformats.org/spreadsheetml/2006/main';
  const xml = value => String(value ?? '').replace(/[\u0000-\u0008\u000b\u000c\u000e-\u001f]/g, '')
    .replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;');
  const width = value => [...String(value ?? '')].reduce((n, c) => n + (c.codePointAt(0) > 255 ? 2 : 1), 0);
  const column = index => { let result = ''; for (index++; index; index = Math.floor((index - 1) / 26)) result = String.fromCharCode(65 + (index - 1) % 26) + result; return result; };
  function parseCsv(csv) {
    const rows = []; let row = [], cell = '', quoted = false;
    const text = String(csv || '').replace(/^\uFEFF/, '');
    for (let i = 0; i < text.length; i++) {
      const c = text[i];
      if (c === '"') { if (quoted && text[i + 1] === '"') { cell += '"'; i++; } else quoted = !quoted; }
      else if (c === ',' && !quoted) { row.push(cell); cell = ''; }
      else if ((c === '\r' || c === '\n') && !quoted) {
        if (c === '\r' && text[i + 1] === '\n') i++;
        row.push(cell); rows.push(row); row = []; cell = '';
      } else cell += c;
    }
    if (cell || row.length) { row.push(cell); rows.push(row); }
    if (quoted) throw new Error('报告内容不完整，无法生成 Excel');
    return rows;
  }
  const preview = value => [...String(value || '')].length > 140 ? [...String(value)].slice(0, 140).join('') + '…（全文见异常明细）' : String(value || '');
  function model(report) {
    const csv = parseCsv(report.csv);
    if (csv[1]?.[0] !== '章节名称') throw new Error('无法识别原下载报告格式');
    const original = csv.slice(2).map((r, index) => ({ r, index: index + 1, abnormal: r[1] === '异常' }));
    const requested = Number(csv[0]?.[3]) || original.length;
    const abnormalCount = original.filter(r => r.abnormal).length;
    const count = value => Number.isFinite(Number(value)) && Number(value) >= 0 ? Number(value) : 0;
    const detailRows = [];
    original.filter(row => row.abnormal).forEach(({ r, index }) => {
      const issues = [['错误原因', r[10]], ['缺失分镜', r[8]], ['缺失原视频', r[9]]].filter(([, value]) => value);
      if (count(r[2]) > count(r[3])) issues.push(['分镜未识别齐全', `应有 ${r[2]}，已识别 ${r[3]}，缺少 ${count(r[2]) - count(r[3])}`]);
      if (count(r[4]) > count(r[5])) issues.push(['视频未保存齐全', `应有 ${r[4]}，已保存 ${r[5]}，缺少 ${count(r[4]) - count(r[5])}`]);
      if (count(r[6])) issues.push(['文件保存失败', `${r[6]} 个文件保存失败`]);
      if (!issues.length) issues.push(['未通过完整性校验', '章节未完成，请重新下载本章或检查扫描状态。']);
      for (const [type, text] of issues) {
        const chars = [...String(text)];
        for (let offset = 0; offset < chars.length; offset += 100) detailRows.push({ values: [index, r[0], type + (offset ? '（续）' : ''), chars.slice(offset, offset + 100).join('')], abnormal: true });
      }
    });
    const main = original.sort((a, b) => Number(b.abnormal) - Number(a.abnormal) || a.index - b.index).map(({ r, index, abnormal }) => ({
      abnormal, values: [index, r[0], r[1], preview(r[10] || (abnormal ? '未通过完整性校验，详见异常明细' : '')),
        preview(r[8]), preview(r[9]), count(r[2]), count(r[3]), count(r[4]), count(r[5]), count(r[6]), preview(r[7]), r[11]],
      alerts: abnormal ? [2, 3, ...(r[8] ? [4] : []), ...(r[9] ? [5] : []), ...(count(r[2]) > count(r[3]) ? [7] : []), ...(count(r[4]) > count(r[5]) ? [9] : []), ...(count(r[6]) ? [10] : [])] : []
    }));
    // Long empty-shot lists are also preserved in full rather than silently truncated.
    original.filter(({ r }) => [...String(r[7] || '')].length > 140).forEach(({ r, index }) => {
      const chars = [...r[7]];
      for (let offset = 0; offset < chars.length; offset += 100) detailRows.push({ values: [index, r[0], '空分镜完整记录', chars.slice(offset, offset + 100).join('')], abnormal: false });
    });
    const summary = `请求 ${requested} 章 · 报告记录 ${original.length} 章 · 异常 ${abnormalCount} 章${requested !== original.length ? ' · 章节记录不齐全' : ''}`;
    return { abnormalCount, sheets: [
      { name: '下载总览', title: '剧集下载检查报告', summary, note: '异常章节已置顶；序号为原下载顺序。红色单元格为异常项，完整原因见“异常明细”。',
        headers: ['序号', '章节名称', '校验状态', '错误原因', '缺失分镜', '缺失原视频', '应有分镜数', '已识别分镜数', '应有原视频数', '实际保存视频数', '保存失败数', '没有内容的分镜', '生成时间'], rows: main },
      { name: '异常明细', title: '异常明细与完整记录', summary, note: detailRows.length ? '长错误按续行完整展示；按原序号定位章节。' : '未发现异常章节。',
        headers: ['原序号', '章节名称', '问题类型', '具体内容'], rows: detailRows }
    ] };
  }
  function worksheet(sheet) {
    const widths = sheet.headers.map((title, i) => Math.min(i === 3 ? 52 : i === 1 ? 38 : 28,
      Math.max(9, width(title) + 3, ...sheet.rows.map(r => Math.max(...String(r.values[i] ?? '').split(/\r?\n/).map(width)) + 3))));
    const textCell = (ref, value, style) => `<c r="${ref}" s="${style}" t="inlineStr"><is><t xml:space="preserve">${xml(value)}</t></is></c>`;
    const lastCol = column(sheet.headers.length - 1), lastRow = Math.max(5, sheet.rows.length + 5);
    let data = `<row r="2" ht="28" customHeight="1">${textCell('A2', sheet.title, 5)}</row>`;
    data += `<row r="3" ht="24" customHeight="1">${textCell('A3', sheet.summary, 0)}</row>`;
    data += `<row r="4" ht="30" customHeight="1">${textCell('A4', sheet.note, 0)}</row>`;
    data += `<row r="5" ht="30" customHeight="1">${sheet.headers.map((h, i) => textCell(`${column(i)}5`, h, 1)).join('')}</row>`;
    sheet.rows.forEach((row, index) => {
      const number = index + 6;
      const lines = Math.max(1, ...row.values.map((v, i) => String(v ?? '').split(/\r?\n/).reduce((n, line) => n + Math.max(1, Math.ceil(width(line) / Math.max(1, widths[i] - 3))), 0)));
      data += `<row r="${number}" ht="${Math.min(409, Math.max(28, lines * 17 + 10))}" customHeight="1">`;
      row.values.forEach((value, i) => {
        const ref = `${column(i)}${number}`;
        const alert = row.alerts?.includes(i) || (sheet.name === '异常明细' && row.abnormal && i >= 2);
        const style = alert ? 3 : row.abnormal ? 2 : index % 2 ? 4 : 0;
        data += typeof value === 'number' ? `<c r="${ref}" s="${style + 6}"><v>${value}</v></c>` : textCell(ref, value, style);
      });
      data += '</row>';
    });
    return `<?xml version="1.0" encoding="UTF-8"?><worksheet xmlns="${ns}"><dimension ref="A1:${lastCol}${lastRow}"/><sheetViews><sheetView showGridLines="0" workbookViewId="0"><pane xSplit="2" ySplit="5" topLeftCell="C6" activePane="bottomRight" state="frozen"/></sheetView></sheetViews><sheetFormatPr defaultRowHeight="22"/><cols>${widths.map((w, i) => `<col min="${i + 1}" max="${i + 1}" width="${w}" bestFit="1" customWidth="1"/>`).join('')}</cols><sheetData>${data}</sheetData><autoFilter ref="A5:${lastCol}${lastRow}"/><mergeCells count="3"><mergeCell ref="A2:${lastCol}2"/><mergeCell ref="A3:${lastCol}3"/><mergeCell ref="A4:${lastCol}4"/></mergeCells><pageMargins left="0.3" right="0.3" top="0.5" bottom="0.5" header="0.2" footer="0.2"/><pageSetup orientation="landscape"/></worksheet>`;
  }
  function styles() {
    const fills = ['none', 'gray125', 'solid', 'solid', 'solid', 'solid'];
    const colors = ['', '', 'FF263E56', 'FFFFF4F2', 'FFFFDAD6', 'FFF3F6FA'];
    const configs = [[0,0],[1,2],[0,3],[2,4],[0,5],[3,0]];
    const xfs = [49, 0].flatMap(format => configs.map(([font,fill]) => `<xf numFmtId="${format}" fontId="${font}" fillId="${fill}" borderId="0" xfId="0" applyNumberFormat="1" applyFill="1" applyFont="1" applyAlignment="1"><alignment horizontal="${format === 0 ? 'center' : 'left'}" vertical="center" wrapText="1"/></xf>`));
    return `<?xml version="1.0" encoding="UTF-8"?><styleSheet xmlns="${ns}"><fonts count="4">${['<color rgb="FF243247"/>','<b/><color rgb="FFFFFFFF"/>','<b/><color rgb="FFB42318"/>','<b/><color rgb="FF172B45"/>'].map((s,i)=>`<font><sz val="${i===3?16:11}"/><name val="Microsoft YaHei"/>${s}</font>`).join('')}</fonts><fills count="6">${fills.map((p,i)=>`<fill><patternFill patternType="${p}">${colors[i]?`<fgColor rgb="${colors[i]}"/><bgColor indexed="64"/>`:''}</patternFill></fill>`).join('')}</fills><borders count="1"><border><left/><right/><top/><bottom/><diagonal/></border></borders><cellStyleXfs count="1"><xf numFmtId="0" fontId="0" fillId="0" borderId="0"/></cellStyleXfs><cellXfs count="12">${xfs.join('')}</cellXfs><cellStyles count="1"><cellStyle name="Normal" xfId="0" builtinId="0"/></cellStyles></styleSheet>`;
  }
  // ZIP stored entries avoid a runtime dependency and work offline in the embedded browser.
  function zip(files) {
    const encoder = new TextEncoder(), parts = [], central = []; let offset = 0;
    const crc32 = bytes => { let crc = 0xffffffff; for (const byte of bytes) { crc ^= byte; for (let i=0;i<8;i++) crc = (crc >>> 1) ^ ((crc & 1) ? 0xedb88320 : 0); } return (crc ^ 0xffffffff) >>> 0; };
    const header = size => { const bytes = new Uint8Array(size); return { bytes, view: new DataView(bytes.buffer) }; };
    for (const [path, text] of Object.entries(files)) {
      const name = encoder.encode(path), data = encoder.encode(text), crc = crc32(data), local = header(30), entry = header(46);
      const l = local.view; l.setUint32(0,0x04034b50,true);l.setUint16(4,20,true);l.setUint32(14,crc,true);l.setUint32(18,data.length,true);l.setUint32(22,data.length,true);l.setUint16(26,name.length,true);
      const c = entry.view;c.setUint32(0,0x02014b50,true);c.setUint16(4,20,true);c.setUint16(6,20,true);c.setUint32(16,crc,true);c.setUint32(20,data.length,true);c.setUint32(24,data.length,true);c.setUint16(28,name.length,true);c.setUint32(42,offset,true);
      parts.push(local.bytes,name,data);central.push(entry.bytes,name);offset += 30 + name.length + data.length;
    }
    const centralSize=central.reduce((n,v)=>n+v.length,0), end=header(22);end.view.setUint32(0,0x06054b50,true);end.view.setUint16(8,central.length/2,true);end.view.setUint16(10,central.length/2,true);end.view.setUint32(12,centralSize,true);end.view.setUint32(16,offset,true);
    return new Blob([...parts,...central,end.bytes],{type:'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet'});
  }
  function toBlob(report) {
    const document = model(report), relns = 'http://schemas.openxmlformats.org/package/2006/relationships', office = 'http://schemas.openxmlformats.org/officeDocument/2006/relationships';
    const files = {
      '[Content_Types].xml': `<?xml version="1.0"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/><Override PartName="/xl/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.styles+xml"/>${document.sheets.map((_,i)=>`<Override PartName="/xl/worksheets/sheet${i+1}.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/>`).join('')}</Types>`,
      '_rels/.rels': `<Relationships xmlns="${relns}"><Relationship Id="rId1" Type="${office}/officeDocument" Target="xl/workbook.xml"/></Relationships>`,
      'xl/workbook.xml': `<workbook xmlns="${ns}" xmlns:r="${office}"><bookViews><workbookView/></bookViews><sheets>${document.sheets.map((s,i)=>`<sheet name="${xml(s.name)}" sheetId="${i+1}" r:id="rId${i+1}"/>`).join('')}</sheets></workbook>`,
      'xl/_rels/workbook.xml.rels': `<Relationships xmlns="${relns}">${document.sheets.map((_,i)=>`<Relationship Id="rId${i+1}" Type="${office}/worksheet" Target="worksheets/sheet${i+1}.xml"/>`).join('')}<Relationship Id="styles" Type="${office}/styles" Target="styles.xml"/></Relationships>`,
      'xl/styles.xml': styles()
    };
    document.sheets.forEach((sheet,i)=>{ files[`xl/worksheets/sheet${i+1}.xml`]=worksheet(sheet); });
    return zip(files);
  }
  return { toBlob, model, parseCsv, fileName: report => String(report.fileName || '剧集下载错误分析报告.xlsx').replace(/\.(csv|xlsx)$/i, '') + '.xlsx' };
})();
