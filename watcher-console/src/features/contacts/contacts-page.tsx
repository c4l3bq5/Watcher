import { useMemo, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { CheckCircle2, Contact, Link2, Plus, Search, Trash2 } from 'lucide-react'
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

interface CorpBookmark {
  name: string
  url: string
}

export function ContactsPage() {
  const qc = useQueryClient()
  const { handleError } = useReauth()

  const [tab, setTab] = useState<'contacts' | 'links'>('contacts')
  const [search, setSearch] = useState('')
  const [selectedGroupId, setSelectedGroupId] = useState('')
  const [draftBookmarksByGroup, setDraftBookmarksByGroup] = useState<Record<string, CorpBookmark[]>>({})
  const [newName, setNewName] = useState('')
  const [newUrl, setNewUrl] = useState('')
  const [feedback, setFeedback] = useState<string | null>(null)

  const { data: contacts = [], isLoading } = useQuery({
    queryKey: ['contacts'],
    queryFn: listContacts,
  })

  const { data: groups = [] } = useQuery({
    queryKey: ['groups'],
    queryFn: listGroups,
  })

  const effectiveGroupId = selectedGroupId || groups[0]?.id || ''

  const { data: groupDetail } = useQuery({
    queryKey: ['group', effectiveGroupId],
    queryFn: () => getGroupDetail(effectiveGroupId),
    enabled: !!effectiveGroupId,
  })

  const serverBookmarks = useMemo(() => {
    const corp = (groupDetail?.policy?.corporateLinks as Record<string, unknown> | undefined) || {}
    return Array.isArray(corp.bookmarks)
      ? (corp.bookmarks as Array<Record<string, unknown>>)
          .filter((b) => typeof b.name === 'string' && typeof b.url === 'string')
          .map((b) => ({ name: b.name as string, url: b.url as string }))
      : []
  }, [groupDetail])

  const bookmarks = draftBookmarksByGroup[effectiveGroupId] ?? serverBookmarks

  const setBookmarks = (next: CorpBookmark[]) => {
    setDraftBookmarksByGroup((prev) => ({ ...prev, [effectiveGroupId]: next }))
  }

  const saveLinksMutation = useMutation({
    mutationFn: async (next: CorpBookmark[]) => {
      if (!groupDetail || !effectiveGroupId) return
      const pol = {
        ...(groupDetail.policy || {}),
        corporateLinks: {
          ...((groupDetail.policy?.corporateLinks as Record<string, unknown>) || {}),
          bookmarks: next,
        },
      }
      await updateGroupPolicy(effectiveGroupId, pol, false)
    },
    onSuccess: () => {
      setFeedback('Enlaces corporativos guardados en la política del grupo.')
      setDraftBookmarksByGroup((prev) => {
        const copy = { ...prev }
        delete copy[effectiveGroupId]
        return copy
      })
      qc.invalidateQueries({ queryKey: ['group', effectiveGroupId] })
    },
    onError: (err, next) => {
      if (!handleError(err, () => saveLinksMutation.mutate(next))) {
        setFeedback(`Error guardando enlaces: ${(err as Error).message}`)
      }
    },
  })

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
          Enlaces corporativos ({bookmarks.length})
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
              <CardDescription>Se muestran en la pestaña Enlaces del Launcher corporativo.</CardDescription>
            </div>
            <select
              value={effectiveGroupId}
              onChange={(e) => setSelectedGroupId(e.target.value)}
              className="bg-card border border-input rounded-md px-3 py-2 text-sm"
            >
              {groups.map((g) => (
                <option key={g.id} value={g.id}>
                  {g.name}
                </option>
              ))}
            </select>
          </CardHeader>
          <CardContent className="space-y-4">
            <form
              onSubmit={(e) => {
                e.preventDefault()
                if (!newName.trim() || !newUrl.trim()) return
                const next = [...bookmarks, { name: newName.trim(), url: newUrl.trim() }]
                setBookmarks(next)
                setNewName('')
                setNewUrl('')
                saveLinksMutation.mutate(next)
              }}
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
              <Button type="submit" disabled={saveLinksMutation.isPending} className="inline-flex items-center gap-2">
                <Plus className="w-4 h-4" />
                Agregar enlace
              </Button>
            </form>

            {bookmarks.length === 0 ? (
              <EmptyState title="Sin enlaces" description="Agrega enlaces corporativos para este grupo." />
            ) : (
              <div className="divide-y divide-border border border-border rounded-lg">
                {bookmarks.map((b, idx) => (
                  <div key={`${b.url}-${idx}`} className="flex items-center justify-between px-4 py-2.5 text-sm">
                    <div>
                      <p className="font-medium">{b.name}</p>
                      <p className="text-xs text-muted-foreground font-mono">{b.url}</p>
                    </div>
                    <Button
                      size="sm"
                      variant="ghost"
                      className="text-destructive"
                      onClick={() => {
                        const next = bookmarks.filter((_, i) => i !== idx)
                        setBookmarks(next)
                        saveLinksMutation.mutate(next)
                      }}
                    >
                      <Trash2 className="w-4 h-4" />
                    </Button>
                  </div>
                ))}
              </div>
            )}
          </CardContent>
        </Card>
      )}
    </div>
  )
}
