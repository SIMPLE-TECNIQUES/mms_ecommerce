from pathlib import Path
import re
from docx import Document
from docx.shared import Inches, Pt, RGBColor
from docx.enum.text import WD_ALIGN_PARAGRAPH
from docx.enum.table import WD_TABLE_ALIGNMENT, WD_CELL_VERTICAL_ALIGNMENT
from docx.oxml import OxmlElement
from docx.oxml.ns import qn
from docx.opc.constants import RELATIONSHIP_TYPE as RT

ROOT = Path(__file__).resolve().parent
OUT = ROOT / 'MMS_Ecommerce_Technical_Documentation.docx'
doc = Document()
sec = doc.sections[0]
sec.page_width, sec.page_height = Inches(8.27), Inches(11.69)
sec.top_margin = sec.bottom_margin = Inches(.7)
sec.left_margin = sec.right_margin = Inches(.65)
for name in ['Normal', 'Title', 'Subtitle', 'Heading 1', 'Heading 2', 'Heading 3']:
    sty = doc.styles[name]
    sty.font.name = 'Calibri'
    sty.font.color.rgb = RGBColor(0,0,0)
doc.styles['Normal'].font.size = Pt(10.5)
doc.styles['Normal'].paragraph_format.space_after = Pt(6)
doc.styles['Normal'].paragraph_format.line_spacing = 1.08
for sty in doc.styles:
    if sty.type == 1:
        ppr=sty.element.find(qn('w:pPr'))
        if ppr is not None:
            for border in list(ppr.findall(qn('w:pBdr'))):ppr.remove(border)
for name, size in [('Title',26),('Heading 1',17),('Heading 2',13),('Heading 3',11.5)]:
    sty=doc.styles[name]
    sty.font.size=Pt(size)
    sty.paragraph_format.space_before=Pt(14)
    sty.paragraph_format.space_after=Pt(7)
    sty.paragraph_format.keep_with_next=True
doc.core_properties.title = 'MMS Ecommerce Platform Technical Documentation'
doc.core_properties.subject = 'Features architecture code concepts APIs database and source locations'
doc.core_properties.author = 'MMS Project'

def link(p, label, target):
    if target.startswith('#'):
        p.add_run(label)
        return
    if re.match(r'^[A-Za-z]:/',target):
        target = 'file:///' + target.replace(' ', '%20')
    elif not re.match(r'^https?://',target):
        target = (ROOT / target).as_uri()
    rel=p.part.relate_to(target,RT.HYPERLINK,is_external=True)
    h=OxmlElement('w:hyperlink'); h.set(qn('r:id'),rel)
    r=OxmlElement('w:r'); pr=OxmlElement('w:rPr')
    color=OxmlElement('w:color'); color.set(qn('w:val'),'0563C1');pr.append(color)
    r.append(pr); t=OxmlElement('w:t');t.text=label;r.append(t);h.append(r);p._p.append(h)

TOKEN = re.compile(r'(\[[^\]]+\]\((?:<[^>]+>|[^)]+)\)|\*\*[^*]+\*\*|`[^`]+`)')
def inline(p,text):
    for chunk in TOKEN.split(text):
        if not chunk: continue
        m=re.match(r'\[([^\]]+)\]\((.*)\)$',chunk)
        if m: link(p,m[1],m[2].strip('<>'))
        elif chunk.startswith('**'):
            p.add_run(chunk[2:-2]).bold=True
        elif chunk.startswith('`'):
            run=p.add_run(chunk[1:-1]);run.font.name='Consolas';run.font.size=Pt(9)
        else: p.add_run(chunk)

def table(lines):
    rows=[]
    for s in lines:
        cells=[x.strip() for x in s.strip().strip('|').split('|')]
        if all(re.fullmatch(r':?-+:?',c) for c in cells):continue
        rows.append(cells)
    n=len(rows[0]);t=doc.add_table(rows=0,cols=n);t.alignment=WD_TABLE_ALIGNMENT.CENTER;t.autofit=False
    widths = {2:[2.35,4.62],3:[1.7,2.5,2.77],4:[.6,2.5,2.95,.92]}.get(n,[6.97/n]*n)
    # Source maps need extra width for explanations; endpoint columns wrap naturally.
    if n==4 and 'Layer' in rows[0]: widths=[1.2,2.6,2.25,.92]
    if n==4 and rows[0][-1]=='Success':widths=[.55,2.0,3.4,1.02]
    borders=OxmlElement('w:tblBorders')
    for key in ['top','left','bottom','right','insideH','insideV']:
        b=OxmlElement('w:'+key);b.set(qn('w:val'),'single');b.set(qn('w:sz'),'4');b.set(qn('w:color'),'D9D9D9');borders.append(b)
    t._tbl.tblPr.append(borders)
    for idx,row in enumerate(rows):
        cells=t.add_row().cells
        trpr=cells[0]._tc.getparent().get_or_add_trPr()
        no=OxmlElement('w:cantSplit');trpr.append(no)
        if idx==0:
            hdr=OxmlElement('w:tblHeader');trpr.append(hdr)
        for j,cell in enumerate(cells):
            cell.width=Inches(widths[j]);cell.vertical_alignment=WD_CELL_VERTICAL_ALIGNMENT.CENTER
            tcpr=cell._tc.get_or_add_tcPr()
            shade=OxmlElement('w:shd');shade.set(qn('w:fill'),'E4EAF1' if idx==0 else ('F6F8FA' if idx%2==0 else 'FFFFFF'));tcpr.append(shade)
            margins=OxmlElement('w:tcMar')
            for side in ['top','left','bottom','right']:
                e=OxmlElement('w:'+side);e.set(qn('w:w'),'85');e.set(qn('w:type'),'dxa');margins.append(e)
            tcpr.append(margins)
            p=cell.paragraphs[0];p.paragraph_format.space_after=Pt(2);p.paragraph_format.space_before=Pt(2);p.paragraph_format.line_spacing=1.0
            if idx==0:p.paragraph_format.keep_with_next=True
            inline(p,row[j] if j<len(row) else '')
            for run in p.runs:
                run.font.size=Pt(9)
                if idx==0:run.bold=True
    doc.add_paragraph().paragraph_format.space_after=Pt(2)

def markdown(path,appendix=False):
    lines=path.read_text(encoding='utf-8').splitlines();i=0
    while i<len(lines):
        line=lines[i]
        if not line.strip():i+=1;continue
        if line.startswith('```'):
            lang=line[3:].strip();block=[];i+=1
            while i<len(lines) and not lines[i].startswith('```'):block.append(lines[i]);i+=1
            i+=1
            if lang=='mermaid':
                desc=('Browser → Angular pages and shared services → Go HTTP API → PostgreSQL repository and database. Browser storage and fallback data support the interface; Google Identity Services supplies credentials for backend verification.' if 'flowchart' in '\n'.join(block) else 'Categories group products. Carts and orders contain product line items. Users own sessions and may be linked to carts, orders and service requests. Service requests may reference a product and category. The table above describes the keys and constraints.')
                doc.add_paragraph(desc)
            else:
                for s in block:
                    p=doc.add_paragraph();p.paragraph_format.space_after=Pt(0);p.paragraph_format.line_spacing=1.0
                    run=p.add_run(s);run.font.name='Consolas';run.font.size=Pt(8.5)
                doc.add_paragraph().paragraph_format.space_after=Pt(2)
            continue
        if line.startswith('|'):
            block=[]
            while i<len(lines) and lines[i].startswith('|'):block.append(lines[i]);i+=1
            table(block);continue
        m=re.match(r'^(#{1,4})\s+(.*)',line)
        if m:
            level=len(m[1]);title=m[2]
            if level==1 and not appendix:
                title='MMS Ecommerce Platform Technical Documentation';style='Title'
            elif level==1:style='Heading 1'
            else:style='Heading '+str(min(level-1+(1 if appendix else 0),3))
            title=re.sub(r'[^\w\s]',' ',title);title=re.sub(r'\s+',' ',title).strip()
            doc.add_paragraph(title,style);i+=1;continue
        m=re.match(r'^([-*]|\d+\.)\s+(.*)',line)
        if m:
            p=doc.add_paragraph(style='List Bullet' if m[1] in '-*' else 'Normal')
            if m[1] not in '-*':
                p.paragraph_format.left_indent=Inches(.22);p.paragraph_format.first_line_indent=Inches(-.22)
                p.add_run(m[1]+' ')
            inline(p,m[2]);i+=1;continue
        block=[line.strip()];i+=1
        while i<len(lines) and lines[i].strip() and not re.match(r'^(#|\||```|[-*] |\d+\. )',lines[i]):
            block.append(lines[i].strip());i+=1
        p=doc.add_paragraph();inline(p,' '.join(block))

markdown(ROOT/'TECHNICAL_DOCUMENTATION.md')
doc.add_page_break()
markdown(ROOT/'SOURCE_CODE_MAP.md',True)
doc.add_page_break()
markdown(ROOT/'VERIFICATION.md',True)
foot=sec.footer.paragraphs[0];foot.alignment=WD_ALIGN_PARAGRAPH.RIGHT
r=foot.add_run('MMS Technical Documentation  |  ');r.font.size=Pt(8)
f=OxmlElement('w:fldSimple');f.set(qn('w:instr'),'PAGE');foot._p.append(f)
doc.save(OUT)
print(str(OUT))
print('Paragraphs',len(doc.paragraphs),'Tables',len(doc.tables))
