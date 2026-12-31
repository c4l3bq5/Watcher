import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { CheckCircle2, Image as ImageIcon, Send, Trash2, Upload } from 'lucide-react'
import {
  deleteWallpaper,
  getGroupDetail,
  listGroups,
  listWallpapers,
  presignUpload,
  registerR2Wallpaper,
  updateGroupPolicy,
  uploadWallpaper,
} from '@/api/client'
import type { WallpaperItem } from '@/api/schemas'
import { useReauth } from '@/app/reauth-context'
import { ApiError } from '@/lib/errors'
import { computeSha256Hex, uploadFileToPresignedUrl } from '@/lib/r2-upload'
import { formatLaPaz } from '@/lib/time'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { EmptyState } from '@/components/EmptyState'

export function WallpapersPage() {
  const qc = useQueryClient()
  const { handleError } = useReauth()

  const [selectedGroupByFile, setSelectedGroupByFile] = useState<Record<string, string>>({})
  const [targetByFile, setTargetByFile] = useState<Record<string, string>>({})
  const [uploadPct, setUploadPct] = useState<number | null>(null)
  const [feedback, setFeedback] = useState<string | null>(null)

  const { data: wallpapers = [], isLoading } = useQuery({
    queryKey: ['wallpapers'],
    queryFn: listWallpapers,
  })

  const { data: groups = [] } = useQuery({
    queryKey: ['groups'],
    queryFn: listGroups,
  })

  const uploadMutation = useMutation({
    mutationFn: async (file: File) => {
      const contentType = file.type || 'image/jpeg'
      try {
        setUploadPct(0)
        const sha256 = await computeSha256Hex(file)
        const presign = await presignUpload({
          kind: 'wallpaper',
          filename: file.name,
          contentType,
          sizeBytes: file.size,
        })
        await uploadFileToPresignedUrl(
          presign.uploadUrl,
          file,
          presign.contentType || contentType,
          setUploadPct
        )
        return registerR2Wallpaper({
          filename: file.name,
          objectKey: presign.objectKey,
          sha256,
          contentType: presign.contentType || contentType,
          sizeBytes: file.size,
        })
      } catch (err) {
        if (err instanceof ApiError && err.status === 503) {
          return uploadWallpaper(file)
        }
        throw err
      } finally {
        setUploadPct(null)
      }
    },
    onSuccess: () => {
      setFeedback('Fondo de pantalla subido.')
      qc.invalidateQueries({ queryKey: ['wallpapers'] })
    },
    onError: (err, file) => {
      if (!handleError(err, () => uploadMutation.mutate(file))) {
        setFeedback(`Error subiendo imagen: ${(err as Error).message}`)
      }
    },
  })

  const deleteMutation = useMutation({
    mutationFn: (filename: string) => deleteWallpaper(filename),
    onSuccess: () => {
      setFeedback('Fondo eliminado.')
      qc.invalidateQueries({ queryKey: ['wallpapers'] })
    },
    onError: (err, filename) => {
      if (!handleError(err, () => deleteMutation.mutate(filename))) {
        setFeedback(`Error eliminando: ${(err as Error).message}`)
      }
    },
  })

  const applyMutation = useMutation({
    mutationFn: async ({ wp, groupId, target }: { wp: WallpaperItem; groupId: string; target: string }) => {
      const grp = await getGroupDetail(groupId)
      const pol: Record<string, unknown> = {
        ...(grp.policy || {}),
        wallpaper_url: wp.url,
        wallpaper_sha256: wp.sha256,
        wallpaper_target: target,
      }
      if (wp.storageProvider === 'r2' && wp.objectKey) {
        pol.wallpaper_object_key = wp.objectKey
      }
      await updateGroupPolicy(groupId, pol, false)
    },
    onSuccess: () => {
      setFeedback('Fondo aplicado en la política del grupo.')
      qc.invalidateQueries({ queryKey: ['groups'] })
    },
    onError: (err, vars) => {
      if (!handleError(err, () => applyMutation.mutate(vars))) {
        setFeedback(`Error aplicando fondo: ${(err as Error).message}`)
      }
    },
  })

  return (
    <div className="space-y-6">
      <div className="flex flex-col sm:flex-row sm:items-center sm:justify-between gap-4">
        <div>
          <h1 className="text-2xl font-bold flex items-center gap-2">
            <ImageIcon className="w-6 h-6 text-primary" />
            Fondos de pantalla
          </h1>
          <p className="text-muted-foreground text-sm">
            Sube imágenes JPG, PNG o WebP (máx. 10 MB) y aplícalas a grupos.
          </p>
        </div>
        <label className="inline-flex items-center gap-2 px-4 py-2 rounded-md bg-primary text-primary-foreground text-sm font-medium cursor-pointer hover:opacity-90">
          <Upload className="w-4 h-4" />
          {uploadPct !== null ? `Subiendo… ${uploadPct}%` : 'Subir imagen'}
          <input
            type="file"
            accept="image/jpeg,image/png,image/webp"
            className="hidden"
            onChange={(e) => {
              const f = e.target.files?.[0]
              if (f) uploadMutation.mutate(f)
              e.target.value = ''
            }}
          />
        </label>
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

      {isLoading ? (
        <p className="text-muted-foreground">Cargando fondos…</p>
      ) : wallpapers.length === 0 ? (
        <EmptyState
          icon={<ImageIcon className="w-10 h-10 text-muted-foreground" />}
          title="Sin fondos de pantalla"
          description="Sube una imagen para asignarla a tus dispositivos."
        />
      ) : (
        <div className="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-3 gap-6">
          {wallpapers.map((wp) => {
            const groupId = selectedGroupByFile[wp.filename] || groups[0]?.id || ''
            const target = targetByFile[wp.filename] || 'both'
            return (
              <Card key={wp.filename} className="overflow-hidden">
                <div className="aspect-video bg-muted overflow-hidden">
                  <img src={wp.url} alt={wp.filename} className="w-full h-full object-cover" />
                </div>
                <CardHeader className="pb-2">
                  <CardTitle className="text-sm font-mono truncate">{wp.filename}</CardTitle>
                  <CardDescription className="text-xs">
                    {(wp.sizeBytes / 1024).toFixed(0)} KB · {formatLaPaz(wp.updatedAt)}
                  </CardDescription>
                </CardHeader>
                <CardContent className="space-y-3">
                  {groups.length > 0 && (
                    <div className="grid grid-cols-2 gap-2">
                      <select
                        value={groupId}
                        onChange={(e) =>
                          setSelectedGroupByFile((prev) => ({ ...prev, [wp.filename]: e.target.value }))
                        }
                        className="bg-card border border-input rounded-md px-2 py-1.5 text-xs"
                      >
                        {groups.map((g) => (
                          <option key={g.id} value={g.id}>
                            {g.name}
                          </option>
                        ))}
                      </select>
                      <select
                        value={target}
                        onChange={(e) =>
                          setTargetByFile((prev) => ({ ...prev, [wp.filename]: e.target.value }))
                        }
                        className="bg-card border border-input rounded-md px-2 py-1.5 text-xs"
                      >
                        <option value="both">Inicio y Bloqueo</option>
                        <option value="home">Solo Inicio</option>
                        <option value="lock">Solo Bloqueo</option>
                      </select>
                    </div>
                  )}
                  <div className="flex justify-between gap-2">
                    <Button
                      size="sm"
                      className="flex-1 inline-flex items-center gap-1.5"
                      disabled={!groupId || applyMutation.isPending}
                      onClick={() => applyMutation.mutate({ wp, groupId, target })}
                    >
                      <Send className="w-3.5 h-3.5" />
                      Aplicar a grupo
                    </Button>
                    <Button
                      size="sm"
                      variant="outline"
                      onClick={() => deleteMutation.mutate(wp.filename)}
                      disabled={deleteMutation.isPending}
                      className="text-destructive"
                    >
                      <Trash2 className="w-4 h-4" />
                    </Button>
                  </div>
                </CardContent>
              </Card>
            )
          })}
        </div>
      )}
    </div>
  )
}
