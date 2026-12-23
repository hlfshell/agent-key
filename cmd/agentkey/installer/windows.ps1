$ErrorActionPreference = 'Stop'
[Console]::InputEncoding = [Text.UTF8Encoding]::new($false)
[Console]::OutputEncoding = [Text.UTF8Encoding]::new($false)
$options = ConvertFrom-Json -InputObject ([Console]::In.ReadToEnd())
Add-Type -AssemblyName System.Windows.Forms
Add-Type -AssemblyName System.Drawing
[Windows.Forms.Application]::EnableVisualStyles()

$form = [Windows.Forms.Form]::new()
$form.Text = 'agent-key setup'
$form.Font = [Drawing.Font]::new('Segoe UI', 10)
$form.ClientSize = [Drawing.Size]::new(576, 568)
$form.StartPosition = 'CenterScreen'
$form.FormBorderStyle = 'FixedDialog'
$form.MaximizeBox = $false
$form.MinimizeBox = $false
$form.BackColor = [Drawing.Color]::FromArgb(244, 246, 251)
$form.AutoScaleMode = 'Dpi'

function Add-Label($text, $x, $y, $points, $bold) {
    $item = [Windows.Forms.Label]::new()
    $item.Text = $text
    $item.AutoSize = $true
    $item.Location = [Drawing.Point]::new($x, $y)
    $style = if ($bold) { 'Bold' } else { 'Regular' }
    $item.Font = [Drawing.Font]::new('Segoe UI', $points, $style)
    $item.ForeColor = [Drawing.Color]::FromArgb(25, 36, 53)
    $form.Controls.Add($item)
}
function Add-Check($text, $x, $y, $checked) {
    $item = [Windows.Forms.CheckBox]::new()
    $item.Text = $text
    $item.AutoSize = $true
    $item.Location = [Drawing.Point]::new($x, $y)
    $item.Checked = $checked
    $form.Controls.Add($item)
    return $item
}

Add-Label 'Set up agent-key' 24 20 23 $true
Add-Label 'Choose the agents and environments to connect.' 27 69 10 $false
Add-Label 'Agents' 27 111 12 $true
$claude = Add-Check 'Claude Code' 30 143 $true
$opencode = Add-Check 'OpenCode' 195 143 $true
Add-Label 'Environments' 27 190 12 $true
$native = Add-Check 'Windows' 30 222 ($options.distros.Count -eq 0)
$distros = [Windows.Forms.CheckedListBox]::new()
$distros.Location = [Drawing.Point]::new(30, 261)
$distros.Size = [Drawing.Size]::new(516, 155)
$distros.CheckOnClick = $true
foreach ($distro in $options.distros) {
    [void]$distros.Items.Add($distro, $true)
}
if ($distros.Items.Count -eq 0) {
    $distros.Visible = $false
    Add-Label 'No WSL distributions found.' 32 267 10 $false
} else {
    $form.Controls.Add($distros)
}
$startup = Add-Check 'Start agent-key when I sign in' 30 437 $true

$cancel = [Windows.Forms.Button]::new()
$cancel.Text = 'Cancel'
$cancel.Location = [Drawing.Point]::new(330, 507)
$cancel.Size = [Drawing.Size]::new(102, 36)
$cancel.DialogResult = [Windows.Forms.DialogResult]::Cancel
$form.CancelButton = $cancel
$form.Controls.Add($cancel)
$install = [Windows.Forms.Button]::new()
$install.Text = 'Install'
$install.Location = [Drawing.Point]::new(444, 507)
$install.Size = [Drawing.Size]::new(102, 36)
$install.BackColor = [Drawing.Color]::FromArgb(36, 80, 162)
$install.ForeColor = [Drawing.Color]::White
$install.FlatStyle = 'Flat'
$install.Add_Click({
    if ((!$claude.Checked -and !$opencode.Checked) -or (!$native.Checked -and $distros.CheckedItems.Count -eq 0)) {
        [void][Windows.Forms.MessageBox]::Show($form, 'Choose at least one agent and one environment.', 'agent-key setup')
        return
    }
    $form.DialogResult = [Windows.Forms.DialogResult]::OK
})
$form.AcceptButton = $install
$form.Controls.Add($install)
if ($form.ShowDialog() -eq [Windows.Forms.DialogResult]::OK) {
    $agents = @()
    if ($claude.Checked) { $agents += 'claude' }
    if ($opencode.Checked) { $agents += 'opencode' }
    $selected = @()
    if ($native.Checked) { $selected += '' }
    foreach ($distro in $distros.CheckedItems) { $selected += [string]$distro }
    [Console]::WriteLine((ConvertTo-Json -Compress -InputObject @{agents=$agents; distros=$selected; startup=$startup.Checked}))
}
$form.Dispose()
