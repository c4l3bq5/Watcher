import { useMemo, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  Check,
  CheckCircle2,
  Contact,
  Edit3,
  ExternalLink,
  Link2,
  Plus,
  Search,
  Send,
  Trash2,
  X,
} from 'lucide-react'
import {
  getGroupDetail,
  listContacts,
  listGroups,
  updateGroupPolicy,
} from '@/api/client'
import { useReauth } from '@/app/reauth-context'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input-badge'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { EmptyState } from '@/components/EmptyState'

interface CorpLinkItem {
  id: string
  name: string
  url: string
}

function isValidHttpUrl(raw: string): boolean {
  try {
    const u = new URL(raw.trim())
    return (u.protocol === 'http:' || u.protocol === 'https:') && Boolean(u.host)
  } catch {
    return false
  }
}

function buildLinkId(url: string): string {
  let hash = 0
  const s = url.trim().toLowerCase()
  for (let i = 0; i < s.length; i++) {
    hash = ((hash << 5) - hash + s.charCodeAt(i)) | 0
  }
  return `corp_${Math.abs(hash).toString(16)}`
}

function extractOwnLinks(policy: Record<string, unknown> | undefined): CorpLinkItem[] {
  const corp = (policy?.corporateLinks as Record<string, unknown> | undefined) || {}
  const out: CorpLinkItem[] = []
  const seen = new Set<string>()
  for (const key of ['items', 'bookmarks']) {
    const arr = corp[key]
    if (!Array.isArray(arr)) continue
    for (const raw of arr) {
      if (!raw || typeof raw !== 'object') continue
      const rec = raw as Record<string, unknown>
      const name = typeof rec.name === 'string' ? rec.name.trim() : ''
      const url = typeof rec.url === 'string' ? rec.url.trim() : ''
      if (!name || !url) continue
      const lower = url.toLowerCase()
      if (seen.has(lower)) continue
      seen.add(lower)
      const rawId = typeof rec.id === 'string' ? rec.id.trim() : ''
      out.push({ id: rawId || buildLinkId(url), name, url })
    }
  }
  return out
}

export function ContactsPage() {
  const qc = useQueryClient()
  const { handleError } = useReauth()

  const [tab, setTab] = useState<'contacts' | 'links'>('contacts')
  const [search, setSearch] = useState('')
  const [selectedGroupId, setSelectedGroupId] = useState('')
  const [newName, setNewName] = useState('')
  const [newUrl, setNewUrl] = useState('')
  const [editingIdx, setEditingIdx] = useState<number | null>(null)
  const [editName, setEditName] = useState('')
  const [editUrl, setEditUrl] = useState('')
  const [pendingDeleteIdx, setPendingDeleteIdx] = useState<number | null>(null)
  const [feedback, setFeedback] = useState<string | null>(null)
  const [formError, setFormError] = useState<string | null>(null)

  const { data: contacts = [], isLoading } = useQuery({
    queryKey: ['contacts'],
    queryFn: listContacts,
  })

  const { data: groups = [] } = useQuery({
    queryKey: ['groups'],
    queryFn: listGroups,
  })

  const sortedGroups = useMemo(() => {
    return [...groups].sort((a, b) => {
      const aFolder = a.kind === 'folder' ? 1 : 0
      const bFolder = b.kind === 'folder' ? 1 : 0
      if (aFolder !== bFolder) return aFolder - bFolder
      return a.name.localeCompare(b.name)
    })
  }, [groups])

  const effectiveGroupId = selectedGroupId || sortedGroups[0]?.id || ''

  const { data: groupDetail } = useQuery({
    queryKey: ['group', effectiveGroupId],
    queryFn: () => getGroupDetail(effectiveGroupId),
    enabled: !!effectiveGroupId,
  })

  const ownLinks = useMemo(
    () => extractOwnLinks(groupDetail?.policy),
    [groupDetail]
  )

  const inheritedLinks = useMemo(() => {
    const raw = groupDetail?.inheritedLinks || []
    const ownUrls = new Set(ownLinks.map((l) => l.url.toLowerCase()))
    return raw.filter((l) => !ownUrls.has(l.url.toLowerCase()))
  }, [groupDetail, ownLinks])

  const totalEffectiveLinks = ownLinks.length + inheritedLinks.length

  const saveLinksMutation = useMutation({
    mutationFn: async ({ next, message }: { next: CorpLinkItem[]; message: string }) => {
      if (!groupDetail || !effectiveGroupId) return message
      const existingCorp = {
        ...((groupDetail.policy?.corporateLinks as Record<string, unknown>) || {}),
      }
      delete existingCorp.bookmarks
      const pol = {
        ...(groupDetail.policy || {}),
        corporateLinks: {
          ...existingCorp,
          items: next,
        },
      }
      await updateGroupPolicy(effectiveGroupId, pol, false)
      return message
    },
    onSuccess: (message) => {
      setFeedback(message || 'Guardado y enviado a los equipos.')
      setFormError(null)
      setEditingIdx(null)
      setPendingDeleteIdx(null)
      qc.invalidateQueries({ queryKey: ['group', effectiveGroupId] })
      qc.invalidateQueries({ queryKey: ['groups'] })
    },
    onError: (err, vars) => {
      if (!handleError(err, () => saveLinksMutation.mutate(vars))) {
        setFeedback(`Error guardando enlaces: ${(err as Error).message}`)
      }
    },
  })

  const handleAddLink = (e: React.FormEvent) => {
    e.preventDefault()
    const cleanName = newName.trim()
    const cleanUrl = newUrl.trim()
    if (!cleanName || !cleanUrl) {
      setFormError('Ingresa un título y una URL válida.')
      return
    }
    if (!isValidHttpUrl(cleanUrl)) {
      setFormError('La URL debe comenzar con http:// o https://')
      return
    }
    if (ownLinks.some((l) => l.url.toLowerCase() === cleanUrl.toLowerCase())) {
      setFormError('Este enlace ya está registrado en el nodo seleccionado.')
      return
    }
    const next = [...ownLinks, { id: buildLinkId(cleanUrl), name: cleanName, url: cleanUrl }]
    setNewName('')
    setNewUrl('')
    saveLinksMutation.mutate({ next, message: 'Enlace añadido, guardado y enviado a los equipos.' })
  }

  const handleSaveEdit = (idx: number) => {
    const cleanName = editName.trim()
    const cleanUrl = editUrl.trim()
    if (!cleanName || !cleanUrl) {
      setFormError('El título y la URL no pueden quedar vacíos.')
      return
    }
    if (!isValidHttpUrl(cleanUrl)) {
      setFormError('La URL debe comenzar con http:// o https://')
      return
    }
    const next = ownLinks.map((item, i) =>
      i === idx ? { ...item, name: cleanName, url: cleanUrl } : item
    )
    saveLinksMutation.mutate({ next, message: 'Enlace actualizado y enviado a los equipos.' })
  }

  const filteredContacts = contacts.filter((c) => {
    const q = search.toLowerCase()
    return (
      c.fullName.toLowerCase().includes(q) ||
      c.email.toLowerCase().includes(q) ||
      c.department.toLowerCase().includes(q) ||
      c.phone.toLowerCase().includes(q)
    )
  })

  return (
    <div className="space-y-6">
      <div>
        <h1 className="text-2xl font-bold flex items-center gap-2">
          <Contact className="w-6 h-6 text-primary" />
          Contactos y enlaces
        </h1>
        <p className="text-muted-foreground text-sm">
          Directorio corporativo sincronizado desde AD y accesos web del launcher.
        </p>
      </div>

      {feedback && (
        <div className="rounded-lg border border-primary/30 bg-primary/10 px-4 py-2 text-sm flex items-center justify-between">
          <span className="inline-flex items-center gap-2">
            <CheckCircle2 className="w-4 h-4 text-primary" />
            {feedback}
          </span>
          <button onClick={() => setFeedback(null)} className="text-xs text-muted-foreground">
            Cerrar
          </button>
        </div>
      )}

      <div className="flex gap-4 border-b border-border">
        <button
          onClick={() => setTab('contacts')}
          className={`pb-2 text-sm font-medium border-b-2 inline-flex items-center gap-2 ${
            tab === 'contacts' ? 'border-primary text-primary' : 'border-transparent text-muted-foreground'
          }`}
        >
          <Contact className="w-4 h-4" />
          Directorio AD ({contacts.length})
        </button>
        <button
          onClick={() => setTab('links')}
          className={`pb-2 text-sm font-medium border-b-2 inline-flex items-center gap-2 ${
            tab === 'links' ? 'border-primary text-primary' : 'border-transparent text-muted-foreground'
          }`}
        >
          <Link2 className="w-4 h-4" />
          Enlaces corporativos ({totalEffectiveLinks})
        </button>
      </div>

      {tab === 'contacts' ? (
        <Card>
          <CardHeader className="flex flex-col sm:flex-row sm:items-center sm:justify-between gap-3">
            <div>
              <CardTitle className="text-base">Contactos corporativos</CardTitle>
              <CardDescription>Sincronizados hacia los equipos con syncContacts habilitado.</CardDescription>
            </div>
            <div className="relative w-full sm:w-64">
              <Search className="w-4 h-4 text-muted-foreground absolute left-3 top-1/2 -translate-y-1/2" />
              <Input
                className="pl-9"
                value={search}
                onChange={(e) => setSearch(e.target.value)}
                placeholder="Buscar nombre, correo o área..."
              />
            </div>
          </CardHeader>
          <CardContent className="p-0">
            {isLoading ? (
              <p className="p-6 text-sm text-muted-foreground">Cargando contactos…</p>
            ) : filteredContacts.length === 0 ? (
              <div className="p-6">
                <EmptyState title="Sin contactos" description="No hay contactos registrados." />
              </div>
            ) : (
              <div className="overflow-x-auto">
                <table className="w-full text-left text-sm">
                  <thead>
                    <tr className="bg-muted/50 text-muted-foreground text-xs">
                      <th className="px-4 py-2 font-medium">Nombre</th>
                      <th className="px-4 py-2 font-medium">Teléfono</th>
                      <th className="px-4 py-2 font-medium">Correo</th>
                      <th className="px-4 py-2 font-medium">Departamento</th>
                      <th className="px-4 py-2 font-medium">Cargo</th>
                    </tr>
                  </thead>
                  <tbody className="divide-y divide-border">
                    {filteredContacts.map((c) => (
                      <tr key={c.id} className="hover:bg-muted/20">
                        <td className="px-4 py-2 font-medium">{c.fullName}</td>
                        <td className="px-4 py-2 text-xs">{c.phone || '—'}</td>
                        <td className="px-4 py-2 text-xs">{c.email || '—'}</td>
                        <td className="px-4 py-2 text-xs">{c.department || '—'}</td>
                        <td className="px-4 py-2 text-xs">{c.jobTitle || '—'}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}
          </CardContent>
        </Card>
      ) : (
        <Card>
          <CardHeader className="flex flex-col sm:flex-row sm:items-center sm:justify-between gap-3">
            <div>
              <CardTitle className="text-base">Enlaces rápidos del Launcher</CardTitle>
              <CardDescription>
                La consola es la única fuente de verdad: los cambios se guardan y empujan por SSE al nodo y sus descendientes.
              </CardDescription>
            </div>
            <div className="flex flex-wrap items-center gap-2">
              <select
                value={effectiveGroupId}
                onChange={(e) => {
                  setSelectedGroupId(e.target.value)
                  setEditingIdx(null)
                  setPendingDeleteIdx(null)
                  setFormError(null)
                }}
                className="bg-card border border-input rounded-md px-3 py-2 text-sm"
              >
                {sortedGroups.map((g) => (
                  <option key={g.id} value={g.id}>
                    {g.kind === 'folder' ? `[Carpeta] ${g.name}` : `[Perfil] ${g.name}`}
                  </option>
                ))}
              </select>
              <Button
                type="button"
                size="sm"
                variant="outline"
                disabled={saveLinksMutation.isPending || !groupDetail}
                onClick={() =>
                  saveLinksMutation.mutate({
                    next: ownLinks,
                    message: 'Guardado y enviado a los equipos.',
                  })
                }
                className="inline-flex items-center gap-1.5"
              >
                <Send className="w-3.5 h-3.5" />
                Desplegar a equipos
              </Button>
            </div>
          </CardHeader>
          <CardContent className="space-y-4">
            <form
              onSubmit={handleAddLink}
              className="grid grid-cols-1 sm:grid-cols-3 gap-3"
            >
              <Input
                value={newName}
                onChange={(e) => setNewName(e.target.value)}
                placeholder="Título (ej. Portal ERP)"
                required
              />
              <Input
                value={newUrl}
                onChange={(e) => setNewUrl(e.target.value)}
                placeholder="https://erp.empresa.com"
                required
              />
              <Button type="submit" disabled={saveLinksMutation.isPending || !groupDetail} className="inline-flex items-center gap-2">
                <Plus className="w-4 h-4" />
                Añadir enlace
              </Button>
            </form>

            {formError && <p className="text-xs text-destructive">{formError}</p>}

            {totalEffectiveLinks === 0 ? (
              <EmptyState
                title="Sin enlaces corporativos configurados"
                description="Añade enlaces corporativos para este perfil o carpeta."
              />
            ) : (
              <div className="divide-y divide-border border border-border rounded-lg">
                {inheritedLinks.map((b) => (
                  <div
                    key={`inh-${b.sourceGroupId}-${b.url}`}
                    className="flex items-center justify-between gap-3 px-4 py-2.5 text-sm bg-muted/30"
                  >
                    <div className="min-w-0">
                      <div className="flex flex-wrap items-center gap-2">
                        <p className="font-medium truncate">{b.name}</p>
                        <span className="text-[11px] font-medium px-2 py-0.5 rounded-full bg-amber-500/10 text-amber-700 dark:text-amber-300 border border-amber-500/20">
                          Heredado de {b.sourceGroupName}
                        </span>
                      </div>
                      <p className="text-xs text-muted-foreground font-mono truncate">{b.url}</p>
                    </div>
                    <a
                      href={b.url}
                      target="_blank"
                      rel="noreferrer"
                      title="Abrir enlace"
                      className="p-1.5 text-muted-foreground hover:text-foreground shrink-0"
                    >
                      <ExternalLink className="w-4 h-4" />
                    </a>
                  </div>
                ))}

                {ownLinks.map((b, idx) => {
                  const isEditing = editingIdx === idx
                  const isConfirmingDelete = pendingDeleteIdx === idx
                  return (
                    <div
                      key={`${b.id}-${idx}`}
                      className="flex flex-col sm:flex-row sm:items-center justify-between gap-3 px-4 py-2.5 text-sm"
                    >
                      {isEditing ? (
                        <>
                          <div className="grid grid-cols-1 sm:grid-cols-2 gap-2 flex-1">
                            <Input
                              value={editName}
                              onChange={(e) => setEditName(e.target.value)}
                              placeholder="Título"
                              className="h-8 text-xs"
                            />
                            <Input
                              value={editUrl}
                              onChange={(e) => setEditUrl(e.target.value)}
                              placeholder="https://..."
                              className="h-8 text-xs font-mono"
                            />
                          </div>
                          <div className="flex items-center gap-1.5 shrink-0">
                            <Button
                              size="sm"
                              onClick={() => handleSaveEdit(idx)}
                              disabled={saveLinksMutation.isPending}
                              className="h-8 px-2.5 text-xs inline-flex items-center gap-1"
                            >
                              <Check className="w-3.5 h-3.5" />
                              Guardar
                            </Button>
                            <Button
                              size="sm"
                              variant="outline"
                              onClick={() => {
                                setEditingIdx(null)
                                setFormError(null)
                              }}
                              className="h-8 px-2.5 text-xs inline-flex items-center gap-1"
                            >
                              <X className="w-3.5 h-3.5" />
                              Cancelar
                            </Button>
                          </div>
                        </>
                      ) : (
                        <>
                          <div className="min-w-0">
                            <p className="font-medium truncate">{b.name}</p>
                            <p className="text-xs text-muted-foreground font-mono truncate">{b.url}</p>
                          </div>
                          <div className="flex items-center gap-1 shrink-0">
                            <a
                              href={b.url}
                              target="_blank"
                              rel="noreferrer"
                              title="Abrir enlace"
                              className="p-1.5 text-muted-foreground hover:text-foreground"
                            >
                              <ExternalLink className="w-4 h-4" />
                            </a>
                            <Button
                              size="sm"
                              variant="ghost"
                              title="Editar enlace"
                              onClick={() => {
                                setEditingIdx(idx)
                                setEditName(b.name)
                                setEditUrl(b.url)
                                setPendingDeleteIdx(null)
                                setFormError(null)
                              }}
                            >
                              <Edit3 className="w-4 h-4" />
                            </Button>
                            {isConfirmingDelete ? (
                              <div className="flex items-center gap-1">
                                <Button
                                  size="sm"
                                  variant="destructive"
                                  disabled={saveLinksMutation.isPending}
                                  onClick={() => {
                                    const next = ownLinks.filter((_, i) => i !== idx)
                                    saveLinksMutation.mutate({
                                      next,
                                      message: 'Enlace eliminado y cambios enviados a los equipos.',
                                    })
                                  }}
                                  className="h-7 px-2 text-xs"
                                >
                                  Confirmar
                                </Button>
                                <Button
                                  size="sm"
                                  variant="outline"
                                  onClick={() => setPendingDeleteIdx(null)}
                                  className="h-7 px-2 text-xs"
                                >
                                  No
                                </Button>
                              </div>
                            ) : (
                              <Button
                                size="sm"
                                variant="ghost"
                                title="Eliminar enlace"
                                className="text-destructive"
                                onClick={() => setPendingDeleteIdx(idx)}
                              >
                                <Trash2 className="w-4 h-4" />
                              </Button>
                            )}
                          </div>
                        </>
                      )}
                    </div>
                  )
                })}
              </div>
            )}
          </CardContent>
        </Card>
      )}
    </div>
  )
}
