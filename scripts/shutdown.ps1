[CmdletBinding()]
param(
    [switch]$RemoveVolumes
)

$ErrorActionPreference = 'Stop'
$arguments = @('compose', '--env-file', '.env', 'down', '--remove-orphans')

if ($RemoveVolumes) {
    $arguments += '--volumes'
}

& docker @arguments
