// Light member-label content and outline pairs. Keep contrasting hues adjacent.
// github.com/Gokerwow/wrap-it-app/blob/19594b0/extension/tokens.json#L948-L1057
// github.com/auanasgheps/whatsapp-backup-tools/blob/f783a36/wab_viewer/chat_viewer/css/00_tokens_and_resets.css#L116-L125
export const tones = [
  ['#BC285D', '#FFEBF1'], ['#0372A4', '#DEF3FC'], ['#855D29', '#FFF7E5'],
  ['#533FC7', '#EFEBFF'], ['#03776D', '#DFF6F5'], ['#AF4C2B', '#FFEBE6'],
  ['#025AB7', '#E1F0FF'], ['#704931', '#FCEDE3'], ['#B80531', '#FDE8EB'],
  ['#18744A', '#E7FCE3'],
] as const

export function preferredTone(jid: string) {
  let hash = 0
  for (let i = 0; i < jid.length; i++) hash = (Math.imul(hash, 31) + jid.charCodeAt(i)) >>> 0
  return hash % tones.length
}
