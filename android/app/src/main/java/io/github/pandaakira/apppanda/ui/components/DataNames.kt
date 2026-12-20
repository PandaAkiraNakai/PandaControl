package io.github.pandaakira.apppanda.ui.components

import io.github.pandaakira.apppanda.data.models.DiskMount
import io.github.pandaakira.apppanda.data.models.TempEntry
import kotlin.math.roundToLong

/**
 * Nombres legibles para lo que el PC reporta con nombres de kernel: discos
 * (`/run/media/x/HDD` → "HDD"), interfaces de red (`eno1` → "Cable") y
 * sensores (`k10temp-pci-00c3` → "Procesador"). El nombre técnico se sigue
 * mostrando al lado, en chico, para quien lo necesite.
 */

// ─── Discos ──────────────────────────────────────────────────────────────────

/**
 * Un disco por dispositivo. En btrfs cada subvolumen (/root, /srv, /var/log…)
 * aparece como un montaje aparte con el mismo origen y tamaño: mostrarlos
 * todos repetía el disco del sistema seis veces. Se queda con el montaje de
 * ruta más corta de cada uno.
 */
fun List<DiskMount>.physicalDisks(): List<DiskMount> =
    groupBy { it.source to (it.sizeG * 10).roundToLong() }
        .map { (_, group) -> group.minBy { it.mount.length } }

/** Nombre de un disco: "Sistema" para la raíz, o la última carpeta del montaje. */
fun diskName(mount: String): String = when (mount) {
    "/" -> "Sistema"
    "/home" -> "Carpeta personal"
    "/boot", "/boot/efi", "/efi" -> "Arranque"
    else -> mount.trimEnd('/').substringAfterLast('/').ifBlank { mount }
}

// ─── Red ─────────────────────────────────────────────────────────────────────

enum class NetKind { Wired, Wifi, Vpn, Virtual, Other }

fun netKind(name: String): NetKind = when {
    name.startsWith("tailscale") || name.startsWith("wg") || name.startsWith("tun") -> NetKind.Vpn
    name.startsWith("wl") -> NetKind.Wifi
    name.startsWith("en") || name.startsWith("eth") -> NetKind.Wired
    name.startsWith("br-") || name.startsWith("docker") || name.startsWith("veth") ||
        name.startsWith("virbr") || name.startsWith("vnet") || name.startsWith("lxc") ||
        name == "lo" -> NetKind.Virtual
    else -> NetKind.Other
}

fun netLabel(name: String): String = when {
    name.startsWith("tailscale") -> "Tailscale"
    name.startsWith("wg") || name.startsWith("tun") -> "VPN"
    name.startsWith("wl") -> "Wi-Fi"
    name.startsWith("en") || name.startsWith("eth") -> "Cable"
    name.startsWith("docker") || name.startsWith("br-") || name.startsWith("veth") -> "Docker"
    name.startsWith("virbr") || name.startsWith("vnet") -> "Máquinas virtuales"
    name == "lo" -> "Interna"
    else -> name
}

// ─── Temperaturas ────────────────────────────────────────────────────────────

/** Sensores de un mismo componente, con sus umbrales de aviso y alarma. */
data class TempGroup(
    val title: String,
    val chips: String,
    val warnAt: Double,
    val critAt: Double,
    val rows: List<Pair<String, Double>>,
)

private data class TempKind(val order: Int, val title: String, val warn: Double, val crit: Double)

private fun tempKind(chip: String): TempKind = when {
    chip.startsWith("k10temp") || chip.startsWith("coretemp") || chip.startsWith("zenpower") ||
        chip.startsWith("cpu") -> TempKind(0, "Procesador", 80.0, 92.0)
    chip.startsWith("amdgpu") || chip.startsWith("nvidia") || chip.startsWith("nouveau") ||
        chip.startsWith("i915") || chip.startsWith("xe") -> TempKind(1, "Gráfica", 80.0, 95.0)
    chip.startsWith("nvme") -> TempKind(2, "SSD NVMe", 65.0, 78.0)
    chip.startsWith("drivetemp") -> TempKind(3, "Disco", 50.0, 60.0)
    chip.startsWith("spd") || chip.startsWith("jc42") -> TempKind(4, "Memoria RAM", 60.0, 80.0)
    chip.startsWith("iwlwifi") || chip.startsWith("mt7") || chip.startsWith("ath") ->
        TempKind(5, "Wi-Fi", 70.0, 85.0)
    chip.startsWith("acpitz") || chip.startsWith("pch") -> TempKind(6, "Placa base", 70.0, 85.0)
    else -> TempKind(7, chip, 70.0, 85.0)
}

private fun sensorLabel(label: String): String = when {
    label.equals("Tctl", true) || label.equals("Tdie", true) -> "General"
    label.equals("Composite", true) -> "General"
    label.equals("edge", true) -> "Borde"
    label.equals("junction", true) -> "Punto más caliente"
    label.equals("mem", true) -> "Memoria de video"
    label.startsWith("Package", true) -> "Encapsulado"
    label.startsWith("Core ", true) -> "Núcleo ${label.substringAfter(' ')}"
    label.startsWith("Tccd", true) -> "Chip ${label.removePrefix("Tccd")}"
    Regex("temp\\d+").matches(label) -> "Sensor"
    else -> label
}

/**
 * Agrupa las lecturas por componente y las ordena de lo más relevante
 * (procesador, gráfica) a lo menos. Los módulos de RAM se juntan en una sola
 * tarjeta; los demás componentes repetidos se numeran ("SSD NVMe 2").
 */
fun List<TempEntry>.grouped(): List<TempGroup> {
    val byChip = groupBy { it.chip }
    val kinds = byChip.keys.associateWith { tempKind(it) }
    val chipsOfKind = byChip.keys.groupBy { kinds.getValue(it).title }
    val out = mutableListOf<Pair<Int, TempGroup>>()
    chipsOfKind.forEach { (title, chips) ->
        val kind = kinds.getValue(chips.first())
        if (title == "Memoria RAM") {
            val rows = chips.sorted().mapIndexed { i, chip ->
                "Módulo ${i + 1}" to byChip.getValue(chip).maxOf { it.c }
            }
            out += kind.order to TempGroup(title, chips.sorted().joinToString(" · "), kind.warn, kind.crit, rows)
        } else {
            chips.sorted().forEachIndexed { i, chip ->
                val name = if (chips.size > 1) "$title ${i + 1}" else title
                val rows = byChip.getValue(chip).map { sensorLabel(it.label) to it.c }
                out += kind.order to TempGroup(name, chip, kind.warn, kind.crit, rows)
            }
        }
    }
    return out.sortedBy { it.first }.map { it.second }
}
