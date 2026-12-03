[CmdletBinding()]
param()

$ErrorActionPreference = 'Stop'

if (-not (Test-Path '.env')) {
    Copy-Item '.env.example' '.env'
    Write-Host 'Arquivo .env criado a partir de .env.example. Revise os valores locais antes de iniciar serviços.'
}

docker compose --env-file .env config
