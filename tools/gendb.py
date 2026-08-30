#!/usr/bin/env python3
"""Generate the Go ROM database from MAME's neogeo driver."""
import re, sys, collections

src = open('neogeo.cpp', errors='replace').read()

# ---- 1. collect macro definitions used inside ROM_START blocks -------------
macros = {}
for m in re.finditer(r'^#define\s+([A-Z0-9_]+)(\([^)]*\))?\s*\\\n((?:.*\\\n)*.*)$', src, re.M):
    name, params, body = m.group(1), m.group(2), m.group(3)
    body = body.replace('\\\n', '\n')
    body = re.sub(r'/\*.*?\*/', ' ', body, flags=re.S)
    plist = []
    if params:
        plist = [p.strip() for p in params[1:-1].split(',') if p.strip()]
    macros[name] = (plist, body)

def split_args(s):
    out, depth, cur = [], 0, ''
    for ch in s:
        if ch == '(' : depth += 1
        elif ch == ')': depth -= 1
        if ch == ',' and depth == 0:
            out.append(cur.strip()); cur = ''
        else:
            cur += ch
    if cur.strip(): out.append(cur.strip())
    return out

def expand(text, depth=0):
    if depth > 8: return text
    changed = False
    out_lines = []
    for line in text.split('\n'):
        st = line.strip()
        m = re.match(r'^([A-Z][A-Z0-9_]*)\s*(\((.*)\))?\s*$', st)
        if m and m.group(1) in macros and not st.startswith('ROM_'):
            name = m.group(1)
            plist, body = macros[name]
            args = split_args(m.group(3)) if m.group(3) else []
            b = body
            for i, p in enumerate(plist):
                if i < len(args):
                    b = re.sub(r'\b%s\b' % re.escape(p), args[i].replace('\\', '\\\\'), b)
            out_lines.append(b); changed = True
        else:
            out_lines.append(line)
    res = '\n'.join(out_lines)
    return expand(res, depth+1) if changed else res

# ---- 2. parse ROM_START blocks -------------------------------------------
REGION_MAP = {
    'cslot1:maincpu': 'P', 'maincpu': 'P',
    'cslot1:fixed': 'S', 'fixed': 'S',
    'cslot1:audiocpu': 'M', 'audiocpu': 'M',
    'cslot1:audiocrypt': 'MC',
    'cslot1:ymsnd:adpcma': 'VA', 'ymsnd:adpcma': 'VA',
    'cslot1:ymsnd:adpcmb': 'VB', 'ymsnd:adpcmb': 'VB',
    'cslot1:sprites': 'C', 'sprites': 'C',
}

def num(s):
    s = s.strip()
    try: return int(s, 0)
    except Exception: return 0

sets = {}
for m in re.finditer(r'^ROM_START\(\s*(\w+)\s*\)(.*?)^ROM_END', src, re.M | re.S):
    body = re.sub(r'/\*.*?\*/', ' ', m.group(2), flags=re.S)
    body = re.sub(r'//[^\n]*', '', body)
    name, body = m.group(1), expand(body)
    regions = collections.OrderedDict()
    cur = None
    last = None
    for line in body.split('\n'):
        line = line.strip()
        rm = re.match(r'ROM_REGION(16_BE|16_LE|32_BE|32_LE)?\(\s*([^,]+),\s*"([^"]+)"', line)
        if rm:
            tag = rm.group(3)
            cur = REGION_MAP.get(tag)
            if cur is not None:
                regions.setdefault(cur, {'size': num(rm.group(2)), 'loads': []})
            last = None
            continue
        if cur is None: continue
        lm = re.match(r'ROM_LOAD(16_WORD_SWAP|16_BYTE|32_WORD|)(_BIOS)?\(\s*(?:\d+,\s*)?"([^"]+)"\s*,\s*([^,]+),\s*([^,]+),\s*CRC\((\w+)\)', line)
        if lm:
            if lm.group(2):    # BIOS selectable option, not part of the cart
                continue
            kind = {'': 'raw', '16_WORD_SWAP': 'swap', '16_BYTE': 'byte'}.get(lm.group(1), 'raw')
            last = {'file': lm.group(3), 'off': num(lm.group(4)), 'len': num(lm.group(5)),
                    'crc': lm.group(6), 'kind': kind, 'extra': []}
            regions[cur]['loads'].append(last)
            continue
        cm = re.match(r'ROM_CONTINUE\(\s*([^,]+),\s*([^)]+)\)', line)
        if cm and last is not None:
            last['extra'].append(('cont', num(cm.group(1)), num(cm.group(2)))); continue
        rl = re.match(r'ROM_RELOAD\(\s*([^,]+),\s*([^)]+)\)', line)
        if rl and last is not None:
            last['extra'].append(('reload', num(rl.group(1)), num(rl.group(2)))); continue
        ig = re.match(r'ROM_IGNORE\(\s*([^)]+)\)', line)
        if ig and last is not None:
            last['extra'].append(('ignore', 0, num(ig.group(1)))); continue
        fl = re.match(r'ROM_FILL\(\s*([^,]+),\s*([^,]+),\s*([^)]+)\)', line)
        if fl:
            regions[cur]['loads'].append({'file': '', 'off': num(fl.group(1)), 'len': num(fl.group(2)),
                                          'crc': '', 'kind': 'fill', 'fill': num(fl.group(3)), 'extra': []})
            last = None
            continue
    sets[name] = regions

# ---- 3. GAME() lines ------------------------------------------------------
games = []
for m in re.finditer(r'^GAME\(\s*(\d+),\s*(\w+),\s*(\w+),\s*(\w+),\s*\w+,\s*\w+,\s*\w+,\s*\w+,\s*"((?:[^"\\]|\\.)*)",\s*"((?:[^"\\]|\\.)*)"', src, re.M):
    games.append({'year': m.group(1), 'name': m.group(2), 'parent': m.group(3),
                  'machine': m.group(4), 'maker': m.group(5), 'desc': m.group(6)})

# ---- 4. machine_config -> cart slot type ---------------------------------
cart_of = {}
for m in re.finditer(r'^void\s+\w+::(\w+)\(machine_config\s*&config\)\s*\{(.*?)^\}', src, re.M | re.S):
    fn, body = m.group(1), m.group(2)
    cm = re.search(r'cartslot_fixed\(config,\s*"([^"]+)"\)', body)
    if cm: cart_of[fn] = cm.group(1)

# rom_xxx aliases (#define rom_a rom_b)
alias = {}
for m in re.finditer(r'^#define\s+rom_(\w+)\s+rom_(\w+)', src, re.M):
    alias[m.group(1)] = m.group(2)

# ---- 5. emit Go -----------------------------------------------------------
out = []
w = out.append
w('// Code generated by ref/gendb.py from MAME\'s neogeo driver. DO NOT EDIT.')
w('')
w('package romset')
w('')
w('// gameDB describes how every known cartridge is assembled from its ROM')
w('// files. Entries are matched by CRC32 so filename variations between ROM')
w('// set revisions do not matter.')
w('var gameDB = map[string]*Game{')

kindmap = {'raw': 'LoadRaw', 'swap': 'LoadWordSwap', 'byte': 'LoadByte', 'fill': 'LoadFill'}
regorder = ['P', 'S', 'M', 'MC', 'VA', 'VB', 'C']
count = 0
for g in games:
    setname = alias.get(g['name'], g['name'])
    regions = sets.get(setname) or sets.get(g['name'])
    if not regions: continue
    cart = cart_of.get(g['machine'], 'rom')
    count += 1
    desc = g['desc'].replace('\\', '\\\\').replace('"', '\\"')
    maker = g['maker'].replace('\\', '\\\\').replace('"', '\\"')
    w('\t"%s": {Name: "%s", Parent: "%s", Year: "%s", Maker: "%s", Desc: "%s", Cart: "%s", Regions: []Region{'
      % (g['name'], g['name'], g['parent'] if g['parent'] != 'neogeo' else '', g['year'], maker, desc, cart))
    for rk in regorder:
        if rk not in regions: continue
        r = regions[rk]
        w('\t\t{Kind: "%s", Size: 0x%x, Loads: []Load{' % (rk, r['size']))
        for ld in r['loads']:
            extra = ''
            if ld['extra']:
                parts = []
                for (t, o, l) in ld['extra']:
                    parts.append('{Op: "%s", Off: 0x%x, Len: 0x%x}' % (t, o, l))
                extra = ', More: []Chunk{%s}' % ', '.join(parts)
            if ld['kind'] == 'fill':
                w('\t\t\t{Type: LoadFill, Off: 0x%x, Len: 0x%x, Fill: 0x%x},' % (ld['off'], ld['len'], ld.get('fill', 0)))
            else:
                w('\t\t\t{Type: %s, File: "%s", CRC: 0x%s, Off: 0x%x, Len: 0x%x%s},'
                  % (kindmap[ld['kind']], ld['file'], ld['crc'], ld['off'], ld['len'], extra))
        w('\t\t}},')
    w('\t}},')
w('}')
open('../internal/romset/db_gen.go', 'w').write('\n'.join(out) + '\n')
print("games emitted:", count, "of", len(games))
print("cart types:", sorted(set(cart_of.get(g['machine'], 'rom') for g in games)))
