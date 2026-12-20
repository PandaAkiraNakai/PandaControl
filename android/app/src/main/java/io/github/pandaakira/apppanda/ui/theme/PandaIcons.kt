package io.github.pandaakira.apppanda.ui.theme

import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.*
import androidx.compose.material.icons.automirrored.outlined.*
import androidx.compose.material.icons.automirrored.rounded.*
import androidx.compose.material.icons.automirrored.sharp.*
import androidx.compose.material.icons.filled.*
import androidx.compose.material.icons.outlined.*
import androidx.compose.material.icons.rounded.*
import androidx.compose.material.icons.sharp.*
import androidx.compose.runtime.Composable
import androidx.compose.runtime.ReadOnlyComposable
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.graphics.vector.ImageVector

/** Estilo de iconos del tema. Cada tema elige uno y se aplica a TODA la app
 *  vía [PandaIcons], que resuelve la variante correcta de cada icono. */
enum class IconStyle { Outlined, Filled, Rounded, Sharp }

val LocalIconStyle = staticCompositionLocalOf { IconStyle.Outlined }

/**
 * Catálogo de iconos de la app. Cada propiedad devuelve la variante (outlined /
 * filled / rounded / sharp) según [LocalIconStyle]. Las pantallas usan
 * `PandaIcons.xxx` en vez de `Icons.Outlined.Xxx`, así un cambio de tema
 * reestiliza todos los iconos de una.
 */
object PandaIcons {
    @Composable
    @ReadOnlyComposable
    private fun pick(
        outlined: ImageVector,
        filled: ImageVector,
        rounded: ImageVector,
        sharp: ImageVector,
    ): ImageVector = when (LocalIconStyle.current) {
        IconStyle.Outlined -> outlined
        IconStyle.Filled -> filled
        IconStyle.Rounded -> rounded
        IconStyle.Sharp -> sharp
    }

    val analytics: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.Outlined.Analytics, Icons.Filled.Analytics,
            Icons.Rounded.Analytics, Icons.Sharp.Analytics)
    val apps: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.Outlined.Apps, Icons.Filled.Apps,
            Icons.Rounded.Apps, Icons.Sharp.Apps)
    val aspectRatio: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.Outlined.AspectRatio, Icons.Filled.AspectRatio,
            Icons.Rounded.AspectRatio, Icons.Sharp.AspectRatio)
    val bolt: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.Outlined.Bolt, Icons.Filled.Bolt,
            Icons.Rounded.Bolt, Icons.Sharp.Bolt)
    val checkCircle: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.Outlined.CheckCircle, Icons.Filled.CheckCircle,
            Icons.Rounded.CheckCircle, Icons.Sharp.CheckCircle)
    val chevronLeft: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.Outlined.ChevronLeft, Icons.Filled.ChevronLeft,
            Icons.Rounded.ChevronLeft, Icons.Sharp.ChevronLeft)
    val chevronRight: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.Outlined.ChevronRight, Icons.Filled.ChevronRight,
            Icons.Rounded.ChevronRight, Icons.Sharp.ChevronRight)
    val add: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.Outlined.Add, Icons.Filled.Add,
            Icons.Rounded.Add, Icons.Sharp.Add)
    val calendarMonth: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.Outlined.CalendarMonth, Icons.Filled.CalendarMonth,
            Icons.Rounded.CalendarMonth, Icons.Sharp.CalendarMonth)
    val checklist: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.Outlined.Checklist, Icons.Filled.Checklist,
            Icons.Rounded.Checklist, Icons.Sharp.Checklist)
    val deleteIcon: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.Outlined.Delete, Icons.Filled.Delete,
            Icons.Rounded.Delete, Icons.Sharp.Delete)
    val notifications: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.Outlined.Notifications, Icons.Filled.Notifications,
            Icons.Rounded.Notifications, Icons.Sharp.Notifications)
    val close: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.Outlined.Close, Icons.Filled.Close,
            Icons.Rounded.Close, Icons.Sharp.Close)
    val inventory2: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.Outlined.Inventory2, Icons.Filled.Inventory2,
            Icons.Rounded.Inventory2, Icons.Sharp.Inventory2)
    val cloud: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.Outlined.Cloud, Icons.Filled.Cloud,
            Icons.Rounded.Cloud, Icons.Sharp.Cloud)
    val dashboard: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.Outlined.Dashboard, Icons.Filled.Dashboard,
            Icons.Rounded.Dashboard, Icons.Sharp.Dashboard)
    val dns: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.Outlined.Dns, Icons.Filled.Dns,
            Icons.Rounded.Dns, Icons.Sharp.Dns)
    val folder: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.Outlined.Folder, Icons.Filled.Folder,
            Icons.Rounded.Folder, Icons.Sharp.Folder)
    val fullscreen: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.Outlined.Fullscreen, Icons.Filled.Fullscreen,
            Icons.Rounded.Fullscreen, Icons.Sharp.Fullscreen)
    val gridView: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.Outlined.GridView, Icons.Filled.GridView,
            Icons.Rounded.GridView, Icons.Sharp.GridView)
    val keyboardArrowDown: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.Outlined.KeyboardArrowDown, Icons.Filled.KeyboardArrowDown,
            Icons.Rounded.KeyboardArrowDown, Icons.Sharp.KeyboardArrowDown)
    val keyboardArrowUp: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.Outlined.KeyboardArrowUp, Icons.Filled.KeyboardArrowUp,
            Icons.Rounded.KeyboardArrowUp, Icons.Sharp.KeyboardArrowUp)
    val mouse: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.Outlined.Mouse, Icons.Filled.Mouse,
            Icons.Rounded.Mouse, Icons.Sharp.Mouse)
    val myLocation: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.Outlined.MyLocation, Icons.Filled.MyLocation,
            Icons.Rounded.MyLocation, Icons.Sharp.MyLocation)
    val palette: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.Outlined.Palette, Icons.Filled.Palette,
            Icons.Rounded.Palette, Icons.Sharp.Palette)
    val powerSettingsNew: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.Outlined.PowerSettingsNew, Icons.Filled.PowerSettingsNew,
            Icons.Rounded.PowerSettingsNew, Icons.Sharp.PowerSettingsNew)
    val psychology: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.Outlined.Psychology, Icons.Filled.Psychology,
            Icons.Rounded.Psychology, Icons.Sharp.Psychology)
    val settings: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.Outlined.Settings, Icons.Filled.Settings,
            Icons.Rounded.Settings, Icons.Sharp.Settings)
    val settingsRemote: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.Outlined.SettingsRemote, Icons.Filled.SettingsRemote,
            Icons.Rounded.SettingsRemote, Icons.Sharp.SettingsRemote)
    val sportsEsports: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.Outlined.SportsEsports, Icons.Filled.SportsEsports,
            Icons.Rounded.SportsEsports, Icons.Sharp.SportsEsports)
    val systemUpdate: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.Outlined.SystemUpdate, Icons.Filled.SystemUpdate,
            Icons.Rounded.SystemUpdate, Icons.Sharp.SystemUpdate)
    val tune: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.Outlined.Tune, Icons.Filled.Tune,
            Icons.Rounded.Tune, Icons.Sharp.Tune)
    val tv: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.Outlined.Tv, Icons.Filled.Tv,
            Icons.Rounded.Tv, Icons.Sharp.Tv)
    val wifi: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.Outlined.Wifi, Icons.Filled.Wifi,
            Icons.Rounded.Wifi, Icons.Sharp.Wifi)
    val visibility: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.Outlined.Visibility, Icons.Filled.Visibility,
            Icons.Rounded.Visibility, Icons.Sharp.Visibility)
    val visibilityOff: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.Outlined.VisibilityOff, Icons.Filled.VisibilityOff,
            Icons.Rounded.VisibilityOff, Icons.Sharp.VisibilityOff)
    val desktopWindows: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.Outlined.DesktopWindows, Icons.Filled.DesktopWindows,
            Icons.Rounded.DesktopWindows, Icons.Sharp.DesktopWindows)
    val pictureInPicture: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.Outlined.PictureInPictureAlt, Icons.Filled.PictureInPictureAlt,
            Icons.Rounded.PictureInPictureAlt, Icons.Sharp.PictureInPictureAlt)
    val pushPin: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.Outlined.PushPin, Icons.Filled.PushPin,
            Icons.Rounded.PushPin, Icons.Sharp.PushPin)
    val swapHoriz: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.Outlined.SwapHoriz, Icons.Filled.SwapHoriz,
            Icons.Rounded.SwapHoriz, Icons.Sharp.SwapHoriz)
    val verticalSplit: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.Outlined.VerticalSplit, Icons.Filled.VerticalSplit,
            Icons.Rounded.VerticalSplit, Icons.Sharp.VerticalSplit)
    val mic: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.Outlined.Mic, Icons.Filled.Mic,
            Icons.Rounded.Mic, Icons.Sharp.Mic)
    val micOff: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.Outlined.MicOff, Icons.Filled.MicOff,
            Icons.Rounded.MicOff, Icons.Sharp.MicOff)
    val refresh: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.Outlined.Refresh, Icons.Filled.Refresh,
            Icons.Rounded.Refresh, Icons.Sharp.Refresh)
    val memory: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.Outlined.Memory, Icons.Filled.Memory,
            Icons.Rounded.Memory, Icons.Sharp.Memory)
    val thermostat: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.Outlined.Thermostat, Icons.Filled.Thermostat,
            Icons.Rounded.Thermostat, Icons.Sharp.Thermostat)
    val storage: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.Outlined.Storage, Icons.Filled.Storage,
            Icons.Rounded.Storage, Icons.Sharp.Storage)
    val warning: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.Outlined.Warning, Icons.Filled.Warning,
            Icons.Rounded.Warning, Icons.Sharp.Warning)
    val errorOutline: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.Outlined.ErrorOutline, Icons.Filled.ErrorOutline,
            Icons.Rounded.ErrorOutline, Icons.Sharp.ErrorOutline)
    val info: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.Outlined.Info, Icons.Filled.Info,
            Icons.Rounded.Info, Icons.Sharp.Info)
    val schedule: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.Outlined.Schedule, Icons.Filled.Schedule,
            Icons.Rounded.Schedule, Icons.Sharp.Schedule)
    val lock: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.Outlined.Lock, Icons.Filled.Lock,
            Icons.Rounded.Lock, Icons.Sharp.Lock)
    val lockOpen: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.Outlined.LockOpen, Icons.Filled.LockOpen,
            Icons.Rounded.LockOpen, Icons.Sharp.LockOpen)
    val coffee: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.Outlined.Coffee, Icons.Filled.Coffee,
            Icons.Rounded.Coffee, Icons.Sharp.Coffee)
    val playArrow: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.Outlined.PlayArrow, Icons.Filled.PlayArrow,
            Icons.Rounded.PlayArrow, Icons.Sharp.PlayArrow)
    val pause: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.Outlined.Pause, Icons.Filled.Pause,
            Icons.Rounded.Pause, Icons.Sharp.Pause)
    val skipNext: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.Outlined.SkipNext, Icons.Filled.SkipNext,
            Icons.Rounded.SkipNext, Icons.Sharp.SkipNext)
    val skipPrevious: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.Outlined.SkipPrevious, Icons.Filled.SkipPrevious,
            Icons.Rounded.SkipPrevious, Icons.Sharp.SkipPrevious)
    val stop: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.Outlined.Stop, Icons.Filled.Stop,
            Icons.Rounded.Stop, Icons.Sharp.Stop)
    val restartAlt: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.Outlined.RestartAlt, Icons.Filled.RestartAlt,
            Icons.Rounded.RestartAlt, Icons.Sharp.RestartAlt)
    val terminal: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.Outlined.Terminal, Icons.Filled.Terminal,
            Icons.Rounded.Terminal, Icons.Sharp.Terminal)
    val lan: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.Outlined.Lan, Icons.Filled.Lan,
            Icons.Rounded.Lan, Icons.Sharp.Lan)
    val arrowDownward: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.Outlined.ArrowDownward, Icons.Filled.ArrowDownward,
            Icons.Rounded.ArrowDownward, Icons.Sharp.ArrowDownward)
    val arrowUpward: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.Outlined.ArrowUpward, Icons.Filled.ArrowUpward,
            Icons.Rounded.ArrowUpward, Icons.Sharp.ArrowUpward)
    val expandMore: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.Outlined.ExpandMore, Icons.Filled.ExpandMore,
            Icons.Rounded.ExpandMore, Icons.Sharp.ExpandMore)
    val expandLess: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.Outlined.ExpandLess, Icons.Filled.ExpandLess,
            Icons.Rounded.ExpandLess, Icons.Sharp.ExpandLess)
    val history: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.Outlined.History, Icons.Filled.History,
            Icons.Rounded.History, Icons.Sharp.History)
    val musicNote: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.Outlined.MusicNote, Icons.Filled.MusicNote,
            Icons.Rounded.MusicNote, Icons.Sharp.MusicNote)
    val speed: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.Outlined.Speed, Icons.Filled.Speed,
            Icons.Rounded.Speed, Icons.Sharp.Speed)
    val edit: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.Outlined.Edit, Icons.Filled.Edit,
            Icons.Rounded.Edit, Icons.Sharp.Edit)
    val download: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.Outlined.Download, Icons.Filled.Download,
            Icons.Rounded.Download, Icons.Sharp.Download)
    val upload: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.Outlined.Upload, Icons.Filled.Upload,
            Icons.Rounded.Upload, Icons.Sharp.Upload)
    val check: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.Outlined.Check, Icons.Filled.Check,
            Icons.Rounded.Check, Icons.Sharp.Check)
    val place: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.Outlined.Place, Icons.Filled.Place,
            Icons.Rounded.Place, Icons.Sharp.Place)
    val bedtime: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.Outlined.Bedtime, Icons.Filled.Bedtime,
            Icons.Rounded.Bedtime, Icons.Sharp.Bedtime)
    val link: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.Outlined.Link, Icons.Filled.Link,
            Icons.Rounded.Link, Icons.Sharp.Link)
    val developerBoard: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.Outlined.DeveloperBoard, Icons.Filled.DeveloperBoard,
            Icons.Rounded.DeveloperBoard, Icons.Sharp.DeveloperBoard)
    val cable: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.Outlined.Cable, Icons.Filled.Cable,
            Icons.Rounded.Cable, Icons.Sharp.Cable)
    val vpnLock: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.Outlined.VpnLock, Icons.Filled.VpnLock,
            Icons.Rounded.VpnLock, Icons.Sharp.VpnLock)
    val hub: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.Outlined.Hub, Icons.Filled.Hub,
            Icons.Rounded.Hub, Icons.Sharp.Hub)
    val computer: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.Outlined.Computer, Icons.Filled.Computer,
            Icons.Rounded.Computer, Icons.Sharp.Computer)
    val person: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.Outlined.Person, Icons.Filled.Person,
            Icons.Rounded.Person, Icons.Sharp.Person)
    val playCircle: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.Outlined.PlayCircle, Icons.Filled.PlayCircle,
            Icons.Rounded.PlayCircle, Icons.Sharp.PlayCircle)
    val cloudOff: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.Outlined.CloudOff, Icons.Filled.CloudOff,
            Icons.Rounded.CloudOff, Icons.Sharp.CloudOff)
    val inbox: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.Outlined.Inbox, Icons.Filled.Inbox,
            Icons.Rounded.Inbox, Icons.Sharp.Inbox)
    val timer: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.Outlined.Timer, Icons.Filled.Timer,
            Icons.Rounded.Timer, Icons.Sharp.Timer)
    val headphones: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.Outlined.Headphones, Icons.Filled.Headphones,
            Icons.Rounded.Headphones, Icons.Sharp.Headphones)
    val search: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.Outlined.Search, Icons.Filled.Search,
            Icons.Rounded.Search, Icons.Sharp.Search)
    val arrowBack: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.AutoMirrored.Outlined.ArrowBack, Icons.AutoMirrored.Filled.ArrowBack,
            Icons.AutoMirrored.Rounded.ArrowBack, Icons.AutoMirrored.Sharp.ArrowBack)
    val volumeUp: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.AutoMirrored.Outlined.VolumeUp, Icons.AutoMirrored.Filled.VolumeUp,
            Icons.AutoMirrored.Rounded.VolumeUp, Icons.AutoMirrored.Sharp.VolumeUp)
    val volumeOff: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.AutoMirrored.Outlined.VolumeOff, Icons.AutoMirrored.Filled.VolumeOff,
            Icons.AutoMirrored.Rounded.VolumeOff, Icons.AutoMirrored.Sharp.VolumeOff)
    val article: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.AutoMirrored.Outlined.Article, Icons.AutoMirrored.Filled.Article,
            Icons.AutoMirrored.Rounded.Article, Icons.AutoMirrored.Sharp.Article)
    val insertDriveFile: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.AutoMirrored.Outlined.InsertDriveFile, Icons.AutoMirrored.Filled.InsertDriveFile,
            Icons.AutoMirrored.Rounded.InsertDriveFile, Icons.AutoMirrored.Sharp.InsertDriveFile)
    val openInNew: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.AutoMirrored.Outlined.OpenInNew, Icons.AutoMirrored.Filled.OpenInNew,
            Icons.AutoMirrored.Rounded.OpenInNew, Icons.AutoMirrored.Sharp.OpenInNew)
    val logout: ImageVector
        @Composable @ReadOnlyComposable get() = pick(
            Icons.AutoMirrored.Outlined.Logout, Icons.AutoMirrored.Filled.Logout,
            Icons.AutoMirrored.Rounded.Logout, Icons.AutoMirrored.Sharp.Logout)
}

/** Convierte el string del tema ("outlined"/"filled"/...) a [IconStyle]. */
fun iconStyleFromName(name: String): IconStyle = when (name.trim().lowercase()) {
    "filled" -> IconStyle.Filled
    "rounded" -> IconStyle.Rounded
    "sharp" -> IconStyle.Sharp
    else -> IconStyle.Outlined
}
