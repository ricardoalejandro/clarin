import { resultData, toolFields } from './ads'
import type { AdResult, CatalogResult, Fields, Operation, OperationData, Tool } from './model'

const steps = {
  ads_create_campaign: { next: 'ads_create_ad_set', identifiers: ['campaign_id'], title: 'Preparar conjunto de anuncios' },
  ads_create_ad_set: { next: 'ads_create_creative', identifiers: ['ad_set_id', 'adset_id'], title: 'Preparar contenido' },
  ads_create_creative: { next: 'ads_create_ad', identifiers: ['creative_id', 'ad_creative_id'], title: 'Preparar anuncio' },
}
export type AdStep = { tool: Tool; title: string; context: Fields; id: string; generation: string }
export type CreativeOrigin = { draft: string; generation: string; account: string; adSet: string }

function sameId(values: unknown[], account = false) {
  const all = new Set<string>()
  for (const value of values) {
    if (value === undefined || value === null) continue
    if (typeof value !== 'string' && !(typeof value === 'number' && Number.isSafeInteger(value))) return
    const id = account ? String(value).replace(/^act_/, '') : String(value)
    if (!/^[1-9]\d{0,29}$/.test(id)) return
    all.add(id)
  }
  if (all.size === 1) return [...all][0]
}

export function accountFromRow(row: Fields) {
  const id = sameId([row.account_id, row.ad_account_id, row.id], true)
  if (id) return { account_id: id, ad_account_id: String(row.ad_account_id ?? row.account_id ?? row.id) }
}

// Keep the association separate from defaults for new forms. Only the
// result of this exact creative may recover its originating ad set.
export function confirmedCreativeOrigin(op: Operation | undefined, generation: string | undefined, context: Fields): CreativeOrigin | undefined {
  if (!op || op.provider !== 'ads' || op.action !== 'ads_create_creative' || op.state !== 'queued' ||
    op.id !== context.draft || !generation || generation !== context.generation) return
  const account = sameId([context.account_id, context.ad_account_id], true)
  const adSet = sameId([context.adset_id, context.ad_set_id])
  if (account && adSet) return { draft: op.id, generation, account, adSet }
}

// Only carry explicit identifiers between adjacent steps. No parsing of
// prose, no initiating a request and, intentionally, no activation step.
export function nextAdStep(data: OperationData, catalog: CatalogResult | undefined, previous?: CreativeOrigin): AdStep | undefined {
  const { operation, content, generation } = data
  if (!catalog || !generation || catalog.connection.generation !== generation || !catalog.connection.can_write ||
    operation.provider !== 'ads' || operation.state !== 'completed' || !Object.hasOwn(steps, operation.action)) return
  const step = steps[operation.action as keyof typeof steps]
  const tool = catalog.catalog.tools?.find(item => item.name === step.next && item.mode === 'create')
  if (!tool) return
  const input = content.arguments ?? {}
  const account = sameId([input.account_id, input.ad_account_id], true)
  if (!account) return
  const result = data.result as AdResult | undefined
  if (!result || (result.data == null && result.text?.length !== 1)) return
  let row = resultData(result)
  for (let depth = 0; depth < 4 && row && typeof row === 'object'; depth++) {
    if (Array.isArray(row)) {
      if (row.length !== 1) return
      row = row[0]
      continue
    }
    const r = row as Fields
    if (r.error || r.isError === true || r.success === false || sameId([account, r.account_id, r.ad_account_id], true) !== account) return
    if ('data' in r || 'result' in r) {
      if ('id' in r || ('data' in r && 'result' in r) || step.identifiers.some(name => name in r)) return
      row = r.data ?? r.result
      continue
    }
    const id = sameId([r.id, ...step.identifiers.map(name => r[name])])
    if (!id) return
    const context: Fields = { account_id: account, ad_account_id: input.ad_account_id ?? account }
    for (const name of step.identifiers) context[name] = id
    if (operation.action === 'ads_create_creative' && previous?.draft === operation.id && previous.account === account &&
        previous.generation === generation) {
      context.adset_id = previous.adSet
      context.ad_set_id = previous.adSet
    }
    const fields = toolFields(tool)
    // A creative belongs to the account, independent from the ad set.
    if (operation.action !== 'ads_create_ad_set' && !fields.some(f => step.identifiers.includes(f.key))) return
    return { context, id, tool, title: step.title, generation }
  }
}
