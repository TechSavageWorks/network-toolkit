/* Conservative offline network configuration recognition and lexical display.
 * This is not a parser/validator. Never evaluates commands, resolves XML entities,
 * decodes exports, or changes source text. See docs/NETWORK_CONFIG_EDITOR.md. */
(function(root){'use strict';
const languages=Object.freeze([
 ['network-aruba-cx','Aruba AOS-CX config'],['network-aruba-switch','ArubaOS-Switch / ProCurve config'],
 ['network-comware','HPE / H3C Comware config'],['network-fortios','Fortinet FortiOS config'],
 ['network-sonicos','SonicWall SonicOS CLI config'],['network-sonicos-exp','SonicWall SonicOS settings export'],['network-panos-set','Palo Alto PAN-OS set config'],
 ['network-panos-xml','Palo Alto PAN-OS XML config'],['network-cisco-ios','Cisco IOS / IOS-XE config'],
 ['network-cisco-nxos','Cisco NX-OS config'],['network-cisco-asa','Cisco ASA config']
].map(([id,label])=>Object.freeze({id,label,aliases:[]})));
// A settings export colours several runs per pair; its page-held size (512 KiB) on one line needs more
// spans than a CLI configuration, still within the 8 MiB HTML budget.
const EXPORT_SPANS=200000;
const ids=new Set(['network',...languages.map(x=>x.id)]),MAX_DETECT=65536,MAX_PAINT=1000000,MAX_SPANS=100000,MAX_HTML=8*1024*1024;
let budget=null;
function charge(chars,spans=0){if(!budget)return;budget.chars+=chars;budget.spans+=spans;if(budget.chars>MAX_HTML||budget.spans>(budget.maxSpans||MAX_SPANS))throw RangeError('Network syntax display budget exceeded.');}
const escape=s=>{const html=s.replace(/&/g,'&amp;').replace(/</g,'&lt;').replace(/>/g,'&gt;').replace(/"/g,'&quot;');charge(html.length);return html;};
const span=(kind,s)=>{if(!s)return '';const open='<span class="nt-ed-'+kind+'">';charge(open.length+7,1);return open+escape(s)+'</span>';};
// Walk physical lines without normalizing CRLF, CR, BOM, tabs or control bytes.
function lines(text,visit){let at=0;while(at<text.length){let end=at;while(end<text.length&&text[end]!=='\r'&&text[end]!=='\n')end++;let next=end;if(text[next]==='\r')next++;if(text[next]==='\n')next++;visit(text.slice(at,end),text.slice(end,next));at=next;}}
function quoteEnd(s,start,quote){for(let i=start;i<s.length;i++){if(s[i]==='\\'){i++;continue;}if(s[i]===quote)return i+1;}return -1;}
function bannerStart(line){const m=/^\s*banner\s+(?:motd|login|exec)\s+(\^.|[^\s])([\s\S]*)$/i.exec(line);return m&&!m[2].includes(m[1])?m[1]:'';}
function shape(text){const rows=[];let quote='',banner='';lines(text,(line)=>{if(banner){if(line.includes(banner))banner='';return;}if(quote){const end=quoteEnd(line,0,quote);if(end<0)return;quote='';return;}banner=bannerStart(line);if(banner)return;if(/^\s*[!#;]/.test(line)){rows.push(line);return;}let safe='',at=0;for(let i=0;i<line.length;i++){if(line[i]!== '"'&&line[i]!=="'"||i>0&&/[\w]/.test(line[i-1]))continue;safe+=line.slice(at,i);const end=quoteEnd(line,i+1,line[i]);if(end<0){quote=line[i];at=line.length;break;}safe+=' ';i=end-1;at=end;}safe+=line.slice(at);rows.push(safe);});return rows;}
// A decoded SonicOS settings export (.exp): one key=value pair per line (values
// URL-encoded, or decoded too), or the decoded pairs still joined by '&'. Its key
// names are SonicOS's own, so they identify it whatever the file is called.
const exportPair=/^[A-Za-z][A-Za-z0-9]*(?:_[A-Za-z0-9]+)*=/;
const exportJoin=/&(?=[A-Za-z][A-Za-z0-9]*(?:_[A-Za-z0-9]+)*=)/;
const exportMarkers=[['checksumVersion',/^checksumVersion=\d/],['shortProdName',/^shortProdName=/],['sonicOsApi',/^sonicOsApi[A-Za-z]*=/],['passwordUniqueNum',/^passwordUniqueNum=/],
 ['addrObj',/^addrObj[A-Za-z]*_\d+=/],['addro',/^addro_[A-Za-z]+_\d+=/],['svcObj',/^svcObj[A-Za-z]*_\d+=/],['so',/^so_[A-Za-z]+_\d+=/],['zoneObj',/^zoneObj[A-Za-z]*_\d+=/],
 ['schedObj',/^schedObj[A-Za-z]*_\d+=/],['userObj',/^userObj[A-Za-z]*_\d+=/],['adminObj',/^adminObj[A-Za-z]*=/],['policy',/^policy(?:Src|Dst|Action|Svc)[A-Za-z]*_\d+=/],['iface',/^iface_[a-z]+_\d+=/],['logEvt',/^logEvt[A-Za-z]*_\d+=/],['pnac',/^pnac[A-Za-z]+_\d+=/]];
// Lines, or the '&'-joined pairs of a file of only a few lines.
function exportRows(head){let rows=[];lines(head,(line)=>{if(line.trim())rows.push(line);});if(rows.length<8)rows=rows.flatMap(row=>row.split(exportJoin));return rows;}
// Asked first for every file (whatever its extension) and on every redraw
// that needs the language, so it rejects at once what does not start with a
// pair and remembers its last answer.
let exportMemo={text:null,id:''};
function settingsExport(text){
 if(typeof text!=='string'||!text)return '';
 if(exportMemo.text===text)return exportMemo.id;
 const id=exportCheck(text);exportMemo={text,id};return id;
}
function exportCheck(text){
 const start=text.charCodeAt(0)===0xFEFF?1:0;let at=start;while(at<text.length&&' \t\r\n'.includes(text[at]))at++;
 if(!/^[A-Za-z][A-Za-z0-9]*(?:_[A-Za-z0-9]+)*=/.test(text.slice(at,at+256)))return '';
 const head=text.slice(start,MAX_DETECT);
 if(/[\x00-\x08\x0e-\x1f]/.test(head))return '';
 const rows=exportRows(head);if(text.length>MAX_DETECT&&rows.length>1)rows.pop(); // The cut may split the last pair.
 if(rows.length<8)return '';let pairs=0;const found=new Set(),keys=new Set();
 // Two marker families, or four marker keys of one (a sorted export starts with addrObj… only).
 for(const row of rows){if(!exportPair.test(row))continue;pairs++;for(const [name,re] of exportMarkers)if(re.test(row)){found.add(name);if(keys.size<4)keys.add(row.slice(0,row.indexOf('=')).replace(/(?:_\d+)+$/,''));break;}}
 return pairs>=rows.length*0.95&&(found.size>=2||keys.size>=4)?'network-sonicos-exp':'';
}
// Display only: key, its numeric index, '=', then the value. A value is never
// decoded; URL escapes are shown as such and secrets stay one opaque run.
const exportSecret=/(?:(?<!by)pass(?:word|wd|phrase)?|secret|psk|(?:shared|priv|auth|crypt|totp|access|api|pre)key|community|token)(?:_\d+)*$/i;
const exportNumber=/^(?:-?\d+(?:\.\d+)*(?:\/\d+)?|0x[0-9a-f]+|#[0-9a-f]{3,8}|(?=[0-9a-f]*:)[0-9a-f:.]*(?:\/\d+)?|-?\d+(?:[,-]\d+)+)$/i;
function exportValue(value,secret){if(!value)return '';if(secret)return span('string',value);if(exportNumber.test(value))return span('number',value);if(/^(?:on|off|true|false|yes|no|enabled?|disabled?)$/i.test(value))return span('keyword',value);
 let out='',at=0;const re=/(?:%[0-9a-f]{2})+/gi;let m;while((m=re.exec(value))){out+=span('string',value.slice(at,m.index))+span('punctuation',m[0]);at=re.lastIndex;}return out+span('string',value.slice(at));}
function exportPairHTML(part){const m=/^([A-Za-z][A-Za-z0-9]*(?:_[A-Za-z][A-Za-z0-9]*)*)((?:_\d+)*)(=)([\s\S]*)$/.exec(part);if(!m)return escape(part);
 const index=m[2]?m[2].replace(/(_)(\d+)/g,(all,u,n)=>escape(u)+span('number',n)):'';charge(1);return span('property',m[1])+index+m[3]+exportValue(m[4],exportSecret.test(m[1]));}
function exportHighlight(text){let out='';lines(text,(line,eol)=>{charge(eol.length);const parts=line.split(exportJoin);parts.forEach((part,i)=>{if(i){charge(5);out+='&amp;';}out+=exportPairHTML(part);});out+=eol;});return out;}
function detect(text){
 if(typeof text!=='string'||!text)return '';const head=text.slice(0,MAX_DETECT).replace(/^\uFEFF/,'');
 if(/[\x00-\x08\x0e-\x1f]/.test(head))return ''; // Binary/terminal-control export: do not reinterpret it.
 const exported=settingsExport(text);if(exported)return exported;
 const rows=shape(head),has=re=>rows.some(s=>re.test(s)),count=re=>rows.filter(s=>re.test(s)).length;
 const hits=new Set();
 if(has(/^\s*!\s*Version\s+(?:ArubaOS-CX|AOS-CX)\s+(?:[a-z]{1,5}\.)?\d/i))hits.add('network-aruba-cx');
 if(has(/^\s*;[^\r\n]*(?:ProCurve|ArubaOS-Switch|Configuration Editor)[^\r\n]*(?:release|Configuration Editor)/i))hits.add('network-aruba-switch');
 if(has(/^\s*#config-version=(?:FGT|FGVM|FG[0-9]|FortiGate)/i))hits.add('network-fortios');
 if(has(/^\s*ASA Version\s+\d/i))hits.add('network-cisco-asa');
 if(has(/^\s*(?:!\s*)?(?:Cisco )?NX-?OS(?:\s+Software,?\s+|\s*:\s*|\s+)Version\s+\d/i)||has(/^\s*boot\s+nxos\s+\S+/i))hits.add('network-cisco-nxos');
 if(has(/^\s*firmware-version\s+/i)&&has(/^\s*(?:address-(?:object|group)\s+ipv[46]|nat-policy|access-rule\s+ipv[46])\b/i))hits.add('network-sonicos');
 if(has(/^\s*sysname\s+\S+/i)&&has(/^\s*(?:version\s+\d+\.\d+[^\r\n]*\b(?:Release|Test)\b|port\s+link-mode\s+(?:bridge|route))/i)&&has(/^\s*(?:#\s*$|return\s*$|interface\s+(?:GigabitEthernet|Bridge-Aggregation))/i))hits.add('network-comware');
 // The same common words occur in many vendors. Require independent structure.
 const commands=rows.filter(s=>!/^\s*[!#;]/.test(s));const cmd=re=>commands.some(s=>re.test(s));
 if(cmd(/^\s*interface\s+\d+\/\d+\/\d+\s*$/i)&&cmd(/^\s*vlan\s+(?:access|trunk (?:allowed|native))\b/i)&&cmd(/^\s*(?:no\s+)?routing\s*$/i))hits.add('network-aruba-cx');
 if(cmd(/^\s*vlan\s+\d+\s*$/i)&&cmd(/^\s*(?:un)?tagged\s+[a-z]?\d[\d,a-z/-]*\s*$/i)&&cmd(/^\s*(?:name\s+|timesync\s+|snmp-server\s+|spanning-tree\s*)/i))hits.add('network-aruba-switch');
 if(cmd(/^\s*config\s+(?:system|firewall|router|vpn|vdom|antivirus|webfilter)\s+\S+/i)&&cmd(/^\s*set\s+\S+\s+/i)&&cmd(/^\s*end\s*$/i)&&(cmd(/^\s*edit\s+/i)&&cmd(/^\s*next\s*$/i)||count(/^\s*config\s+/i)>1))hits.add('network-fortios');
 const panPaths=new Set();for(const line of commands){const m=/^\s*set\s+(deviceconfig|mgt-config|rulebase|network|zone|shared|vsys)\s+\S+/i.exec(line);if(m)panPaths.add(m[1].toLowerCase());}
 if(panPaths.size>=2&&(panPaths.has('deviceconfig')||panPaths.has('mgt-config')||panPaths.has('rulebase')))hits.add('network-panos-set');
 // Lexical XML recognition only: comments/CDATA cannot supply vendor evidence.
 const xml=head.replace(/<!--[\s\S]*?(?:-->|$)|<!\[CDATA\[[\s\S]*?(?:\]\]>|$)/g,'');
 if(/^\s*(?:<\?xml[^>]*>\s*)?<config\b/i.test(xml)&&/<devices[\s/>]/i.test(xml)&&/<deviceconfig[\s/>]/i.test(xml)&&/<(?:vsys|mgt-config|network)[\s/>]/i.test(xml))hits.add('network-panos-xml');
 if(!hits.size&&cmd(/^\s*(?:version\s+\d+\.\d+|!\s*Cisco IOS)/i)&&cmd(/^\s*interface\s+(?:GigabitEthernet|FastEthernet|TenGigabitEthernet|TwentyFiveGigE|HundredGigE|Vlan)\s*\d/i)&&cmd(/^\s*(?:switchport\s+(?:mode|access|trunk)|line\s+(?:vty|con)|service\s+timestamps)\b/i)&&!cmd(/^\s*config-file-header\b/i))hits.add('network-cisco-ios');
 if(hits.size===1)return [...hits][0];if(hits.size>1)return 'network';
 const families=[/^\s*interface\s+\S+/i,/^\s*(?:switchport\s+(?:mode|access|trunk)|vlan\s+\d+)/i,/^\s*(?:hostname|sysname)\s+\S+/i,/^\s*(?:ip\s+(?:address|route|routing)|snmp-server|spanning-tree)\b/i];
 return families.filter(cmd).length>=3?'network':'';
}
const starters=new Set(('interface vlan switchport router hostname sysname ip ipv6 address description alias set unset edit next end config firewall policy route dhcp enable disable exit return save commit no undo permit deny port trunk bridge tagged untagged forbid name snmp-server snmp-agent spanning-tree timesync ntp sntp logging aaa username user password secret key banner version boot feature line access-list access-group object object-group nameif security-level nat service channel-group lacp duplex speed shutdown routing vrf ospf bgp zone deviceconfig mgt-config rulebase network shared vsys address-object address-group service-object service-group nat-policy access-rule firmware-version checksum config-file-header config-file-trailer').split(' '));
const opaqueFields=new Set(['description','alias','comment','comments','password','passwd','secret','psksecret','private-key','pre-shared-key','community','phash','key-string','encrypted-password','ciphertext']);
function trackQuote(s,state){for(let i=0;i<s.length;i++){if((s[i]!== '"'&&s[i]!=="'")||i>0&&/\w/.test(s[i-1]))continue;const end=quoteEnd(s,i+1,s[i]);if(end<0){state.quote=s[i];return;}i=end-1;}}
const portList=/(?<![\w.\/-])(?:[A-Z]{1,2}\d{1,3}|[Tt]rk\d{1,3})(?:-(?:[A-Z]{1,2}\d{1,3}|[Tt]rk\d{1,3}))?(?:,(?:[A-Z]{1,2}\d{1,3}|[Tt]rk\d{1,3})(?:-(?:[A-Z]{1,2}\d{1,3}|[Tt]rk\d{1,3}))?)*(?![\w.\/-])/;
const valueToken=new RegExp('["\']|'+portList.source+'|\\b\\d+(?:\\.\\d+){0,3}(?:\\/\\d+)?\\b','g');
function values(s,state){let out='',at=0;const re=valueToken;re.lastIndex=0;let m;while((m=re.exec(s))){out+=escape(s.slice(at,m.index));if(/^[A-Za-z]/.test(m[0])){out+=span('variable',m[0]);at=re.lastIndex;continue;}if(m[0]==='"'||m[0]==="'"){const end=quoteEnd(s,m.index+1,m[0]);if(end<0){state.quote=m[0];out+=span('string',s.slice(m.index));return out;}out+=span('string',s.slice(m.index,end));at=end;re.lastIndex=end;}else{out+=span('number',m[0]);at=re.lastIndex;}}return out+escape(s.slice(at));}
// Captured CLI sessions (owner request after v1.21.121): a configuration is often
// saved with the commands typed at the device and the output of show commands.
// A prompt or a show/display command is one command line; a show command that is
// not a configuration starts output, coloured as a report (title rows above a
// ---- rule, the first cell of each table row, `name : value` rows, addresses,
// MAC addresses, numbers and up/down style states) until the next command, prompt
// or configuration header. Configuration lines colour their first lowercase word
// as a command and ArubaOS-Switch port lists (A1-A24,Trk1).
const promptLine=/^([\t \uFEFF]*)([A-Za-z0-9][\w.-]*(?:\([\w.\/-]*\))?[#>])(?=\s|$)([\s\S]*)$/;
const showLine=/^(\s*)((?:sh|sho|show|dis|disp|display)(?=\s|$)[\s\S]*)$/i;
const showsConfig=/^(?:sh|sho|show|dis|disp|display)\s+(?:run|start|config|current|saved)[\w-]*(?=\s|$)/i;
const configTitle=/^\s*(?:(?:running|startup|current|saved) configuration\b[^\r\n]*|building configuration\.*\s*)$/i;
const configEditor=/^\s*;[^\r\n]*(?:ProCurve|ArubaOS-Switch|Configuration Editor)/i;
const ruleRow=/^[\t |+]*[-=]{3,}[-=+| \t]*$/;
const tableCell=/^([\t ]*)(\S+(?: \S+)*?)(?=\s{2,}|\s*\||\s*$)([\s\S]*)$/;
const outputPair=/^([\t ]*)([A-Za-z][^:|\r\n]*?)([\t ]*:)(?=\s|$)([\s\S]*)$/;
const outputToken=/(?<![\w.:\/-])(?:(?:\d{1,3}\.){3}\d{1,3}(?:\/\d{1,2})?|[0-9a-f]{6}-[0-9a-f]{6}|[0-9a-f]{4}\.[0-9a-f]{4}\.[0-9a-f]{4}|[0-9a-f]{2}(?::[0-9a-f]{2}){5}|\d+(?:\.\d+)?%?|(up|yes|enabled?|on|active|forwarding|established|full)|(down|no|disabled?|off|inactive|blocking|err-disabled|notconnect|idle))(?![\w.:\/-])/gi;
const commandWord=/^[a-z][a-z0-9]*(?:-[a-z0-9]+)*$/;
function outputValues(s){let out='',at=0,m;outputToken.lastIndex=0;while((m=outputToken.exec(s))){out+=escape(s.slice(at,m.index))+span(m[1]?'string':m[2]?'comment':'number',m[0]);at=outputToken.lastIndex;}return out+escape(s.slice(at));}
function outputLine(line,rows,i,state){
 if(!line.trim()){state.table=false;return escape(line);}
 if(ruleRow.test(line)){state.table=true;return span('comment',line);}
 const rule=j=>j<rows.length&&ruleRow.test(rows[j][0]);
 if(!state.table&&(rule(i+1)||rows[i+1]&&rows[i+1][0].trim()&&rule(i+2))){const m=/^([\t ]*)([\s\S]*)$/.exec(line);return escape(m[1])+span('property',m[2]);}
 if(state.table){const m=tableCell.exec(line);if(m)return escape(m[1])+span('variable',m[2])+outputValues(m[3]);}
 const pair=outputPair.exec(line);if(pair)return escape(pair[1])+span('property',pair[2])+escape(pair[3])+outputValues(pair[4]);
 return outputValues(line);
}
// A view that colours only the lines it shows (the native editor, a disk-backed
// document) starts from the last line that sets the session state (a prompt, a
// show command or a configuration header), so a table row far below its heading
// is coloured as output wherever the view starts. `context` lines are read for
// state only. Owner report on v1.21.124: colours changed with the scroll position.
const resync=line=>promptLine.test(line)||showLine.test(line)||configTitle.test(line)||configEditor.test(line);
// The start of the context for text that ends at `end` (a line start): the last
// resync line within maxLines lines above, else `end` (no context).
function contextStart(text,end,maxLines=4000){text=String(text);let stop=Math.min(end,text.length);for(let n=0;n<maxLines&&stop>0;n++){let start=stop-1;if(text[start]==='\n'&&text[start-1]==='\r')start--;let from=start;while(from>0&&text[from-1]!=='\n'&&text[from-1]!=='\r')from--;if(resync(text.slice(from,start)))return from;stop=from;}return stop===0?0:Math.min(end,text.length);}
function cliHighlight(text,skip=0){let out='';const state={quote:'',banner:'',output:false,table:false},rows=[];lines(text,(line,eol)=>rows.push([line,eol]));if(skip>=rows.length&&skip>0)return '';rows.forEach(([line,eol],i)=>{if(skip&&i===skip)out='';charge(eol.length);
 if(state.banner){out+=span('string',line)+eol;if(line.includes(state.banner))state.banner='';return;}
 if(state.quote){const end=quoteEnd(line,0,state.quote);if(end<0){out+=span('string',line)+eol;return;}out+=span('string',line.slice(0,end))+escape(line.slice(end))+eol;state.quote='';return;}
 const prompt=promptLine.exec(line),shown=prompt?null:showLine.exec(line);
 if(prompt||shown){const typed=prompt?prompt[3]:shown[2],lead=prompt?/^\s*/.exec(typed)[0]:'';out+=escape(prompt?prompt[1]:shown[1])+(prompt?span('property',prompt[2]):'')+escape(lead)+span('keyword',typed.slice(lead.length))+eol;
  const verb=typed.slice(lead.length);state.output=showLine.test(verb)&&!showsConfig.test(verb);state.table=false;return;}
 if(configTitle.test(line)||state.output&&configEditor.test(line)){state.output=false;out+=span('comment',line)+eol;return;}
 if(state.output){out+=outputLine(line,rows,i,state)+eol;return;}
 if(/^\s*[!#;]/.test(line)){out+=span('comment',line)+eol;return;}
 const m=/^([\t \uFEFF]*)([\w-]+)([\s\S]*)$/.exec(line);if(!m||!starters.has(m[2].toLowerCase())&&!commandWord.test(m[2])){out+=escape(line)+eol;return;}
 charge(m[1].length);let prefix=m[1]+span('keyword',m[2]),rest=m[3],command=m[2].toLowerCase();
 if(command==='banner'){state.banner=bannerStart(line);out+=prefix+span('string',rest)+eol;return;}
 if(command==='no'||command==='undo'){const sub=/^(\s+)([\w-]+)([\s\S]*)$/.exec(rest);if(sub&&starters.has(sub[2].toLowerCase())){charge(sub[1].length);prefix+=sub[1]+span('keyword',sub[2]);rest=sub[3];command=sub[2].toLowerCase();}}
 if(opaqueFields.has(command)){trackQuote(rest,state);out+=prefix+span('string',rest)+eol;return;}
 // Field names are meaningful only in their command position, never in values.
 if(['set','unset','config','ip','ipv6','port','switchport','vlan','object','object-group','service','snmp-server','snmp-agent'].includes(command)){
  const field=/^(\s+)([a-z][\w-]*)([\s\S]*)$/i.exec(rest);if(field){charge(field[1].length);prefix+=field[1]+span('property',field[2]);rest=field[3];if(opaqueFields.has(field[2].toLowerCase())){trackQuote(rest,state);out+=prefix+span('string',rest)+eol;return;}}
 }
 // Sensitive tails and free descriptions remain opaque, including numeric-looking
 // ciphertext. Match unquoted words only; quoted object names are not fields.
 let opaque=-1;const words=/"(?:\\.|[^"\\])*"|'(?:\\.|[^'\\])*'|\b[\w-]+\b/g;let w;while((w=words.exec(rest))){if(opaqueFields.has(w[0].toLowerCase())){opaque=w.index+w[0].length;break;}}
 if(opaque>=0){trackQuote(rest.slice(opaque),state);out+=prefix+values(rest.slice(0,opaque),state)+span('string',rest.slice(opaque))+eol;return;}
 out+=prefix+values(rest,state)+eol;
 });return out;}
function xmlHighlight(text){let out='',at=0;while(at<text.length){const start=text.indexOf('<',at);if(start<0){out+=escape(text.slice(at));break;}out+=escape(text.slice(at,start));let end,kind='keyword';if(text.startsWith('<!--',start)){const close=text.indexOf('-->',start+4);end=close<0?text.length:close+3;kind='comment';}else if(text.startsWith('<![CDATA[',start)){const close=text.indexOf(']]>',start+9);end=close<0?text.length:close+3;kind='string';}else{let quote='';end=start+1;for(;end<text.length;end++){const ch=text[end];if(quote){if(ch===quote)quote='';}else if(ch==='"'||ch==="'")quote=ch;else if(ch==='>'){end++;break;}}}const tag=text.slice(start,end);if(kind!=='keyword')out+=span(kind,tag);else{let p=0;const attrs=/"[^"]*"|'[^']*'/g;let a;while((a=attrs.exec(tag))){out+=span('keyword',tag.slice(p,a.index))+span('string',a[0]);p=attrs.lastIndex;}out+=span('keyword',tag.slice(p));}at=end;}return out;}
function dropLines(text,n){let at=0;for(let i=0;i<n&&at<text.length;i++){while(at<text.length&&text[at]!=='\r'&&text[at]!=='\n')at++;if(text[at]==='\r')at++;if(text[at]==='\n')at++;}return text.slice(at);}
function paint(text,id,options={}){text=String(text);let context=Math.max(0,Math.floor(Number(options?.context)||0));if(!ids.has(id)||id==='network-panos-xml'||id==='network-sonicos-exp'){text=context?dropLines(text,context):text;context=0;}if(!ids.has(id))return {html:escape(text),limited:false,reason:''};
 const previous=budget;budget=null;try{if(text.length>MAX_PAINT)return {html:escape(dropLines(text,context)),limited:true,reason:'Network syntax display is limited to 1,000,000 characters; the complete source remains editable as plain text.'};
 budget={chars:0,spans:0,maxSpans:id==='network-sonicos-exp'?EXPORT_SPANS:MAX_SPANS};return {html:id==='network-panos-xml'?xmlHighlight(text):id==='network-sonicos-exp'?exportHighlight(text):cliHighlight(text,context),limited:false,reason:''};}
 catch(error){if(!(error instanceof RangeError))throw error;budget=null;return {html:escape(dropLines(text,context)),limited:true,reason:'Network syntax display exceeded its token/HTML budget; the complete source remains editable as plain text.'};}
 finally{budget=previous;}
}
function highlight(text,id){return paint(text,id).html;}
root.NTKNetworkConfig=Object.freeze({languages,detect,settingsExport,supports:id=>ids.has(id),highlight,paint,contextStart,MAX_DETECT,MAX_PAINT,MAX_SPANS,MAX_HTML});
})(globalThis);
