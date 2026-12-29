<#
.SYNOPSIS
    Sincroniza contactos corporativos desde Active Directory hacia WatcherMDM Backend.

.EXAMPLE
    .\scripts\ad_sync.ps1 -Mock -ServerUrl "https://tu-backend.onrender.com" -Token "tu_ad_sync_token"
    .\scripts\ad_sync.ps1 -ServerUrl "https://tu-backend.onrender.com" -Token "tu_ad_sync_token"
#>
[CmdletBinding()]
param(
    [switch]$Mock,
    [string]$ServerUrl = $env:WATCHER_SERVER_URL,
    [string]$Token = $env:WATCHER_AD_SYNC_TOKEN,
    [bool]$FullSync = $true
)

$ErrorActionPreference = "Stop"

if ([string]::IsNullOrWhiteSpace($ServerUrl)) {
    throw "Falta -ServerUrl o la variable de entorno WATCHER_SERVER_URL."
}
if ([string]::IsNullOrWhiteSpace($Token)) {
    throw "Falta -Token o la variable de entorno WATCHER_AD_SYNC_TOKEN."
}

$endpoint = "$($ServerUrl.TrimEnd('/'))/api/v1/integrations/ad/sync"

if ($Mock) {
    Write-Host "[ad_sync] Modo -Mock activo: generando 3 contactos corporativos de prueba..."
    $contacts = @(
        @{
            externalId = "mock-ad-001"
            fullName   = "Ana Maria Lopez"
            phone      = "+59170010001"
            email      = "ana.lopez@tercia.com"
            department = "Operaciones"
            jobTitle   = "Jefa de Operaciones"
        },
        @{
            externalId = "mock-ad-002"
            fullName   = "Carlos Eduardo Mendez"
            phone      = "+59170010002"
            email      = "carlos.mendez@tercia.com"
            department = "Sistemas"
            jobTitle   = "Ingeniero de Infraestructura"
        },
        @{
            externalId = "mock-ad-003"
            fullName   = "Valeria Rojas Quispe"
            phone      = "+59170010003"
            email      = "valeria.rojas@tercia.com"
            department = "Recursos Humanos"
            jobTitle   = "Coordinadora de Talento"
        }
    )
} else {
    if (-not (Get-Module -ListAvailable -Name ActiveDirectory)) {
        throw "El modulo de PowerShell 'ActiveDirectory' (RSAT) no esta instalado. Usa -Mock para pruebas."
    }
    Import-Module ActiveDirectory

    Write-Host "[ad_sync] Consultando usuarios habilitados con telefono en Active Directory..."
    $adUsers = Get-ADUser `
        -Filter { Enabled -eq $true -and (TelephoneNumber -like '*' -or Mobile -like '*') } `
        -Properties DisplayName, TelephoneNumber, Mobile, Mail, Department, Title

    $contacts = @()
    foreach ($u in $adUsers) {
        $phone = if (-not [string]::IsNullOrWhiteSpace($u.Mobile)) {
            $u.Mobile.Trim()
        } elseif (-not [string]::IsNullOrWhiteSpace($u.TelephoneNumber)) {
            $u.TelephoneNumber.Trim()
        } else {
            ""
        }

        $displayName = if (-not [string]::IsNullOrWhiteSpace($u.DisplayName)) {
            $u.DisplayName.Trim()
        } else {
            $u.SamAccountName
        }

        $extId = if ($null -ne $u.ObjectGUID) {
            $u.ObjectGUID.ToString()
        } else {
            $u.SamAccountName
        }

        $contacts += @{
            externalId = $extId
            fullName   = $displayName
            phone      = $phone
            email      = if ($u.Mail) { $u.Mail.Trim() } else { "" }
            department = if ($u.Department) { $u.Department.Trim() } else { "" }
            jobTitle   = if ($u.Title) { $u.Title.Trim() } else { "" }
        }
    }
}

$payload = @{
    fullSync = $FullSync
    contacts = @($contacts)
} | ConvertTo-Json -Depth 5

$headers = @{
    "Authorization" = "Bearer $Token"
    "Content-Type"  = "application/json; charset=utf-8"
}

Write-Host "[ad_sync] Enviando $($contacts.Count) contactos a $endpoint (fullSync=$FullSync)..."
$response = Invoke-RestMethod -Method Post -Uri $endpoint -Headers $headers -Body ([System.Text.Encoding]::UTF8.GetBytes($payload))
$response | ConvertTo-Json -Depth 4
