package io.github.pandaakira.apppanda.ui.more
import io.github.pandaakira.apppanda.ui.theme.LocalPandaColors

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.unit.dp
import io.github.pandaakira.apppanda.PandaApp
import io.github.pandaakira.apppanda.ui.components.ActionResultBanner
import io.github.pandaakira.apppanda.ui.components.ConfirmDialog
import io.github.pandaakira.apppanda.ui.components.PandaCard
import io.github.pandaakira.apppanda.ui.components.ScreenHeader
import io.github.pandaakira.apppanda.ui.components.UnlockCard
import io.github.pandaakira.apppanda.ui.components.WakeCard
import io.github.pandaakira.apppanda.ui.components.pandaDeco
import io.github.pandaakira.apppanda.ui.components.rememberActionExecutor
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

private data class PowerOption(
    val action: String,
    val label: String,
    val color: Color,
    val confirmText: String,
)

@Composable
fun PowerScreen(app: PandaApp) {
    val api by app.repository.api.collectAsState()
    val exec = rememberActionExecutor { api }
    val scope = rememberCoroutineScope()
    var pending by remember { mutableStateOf<PowerOption?>(null) }
    var inhibited by remember { mutableStateOf(false) }
    var inhibitRefresh by remember { mutableStateOf(0) }

    LaunchedEffect(api, inhibitRefresh) {
        val current = api ?: return@LaunchedEffect
        inhibited = withContext(Dispatchers.IO) {
            runCatching { current.inhibitState().active }.getOrDefault(false)
        }
    }

    val options = listOf(
        PowerOption("lock", "Bloquear", LocalPandaColors.current.cyan,
            "La sesión queda abierta, con la pantalla bloqueada."),
        PowerOption("suspend", "Suspender", LocalPandaColors.current.yellow,
            "El PC queda en reposo. Podrás despertarlo con Encender si tiene Wake-on-LAN."),
        PowerOption("reboot", "Reiniciar", LocalPandaColors.current.orange,
            "Se cierran todos los programas. Lo que no esté guardado se pierde."),
        PowerOption("off", "Apagar", LocalPandaColors.current.red,
            "Se cierran todos los programas y el PC se apaga. Lo que no esté guardado se pierde."),
    )

    Column(
        modifier = Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(16.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        ScreenHeader("Energía", "Cada acción pide confirmación")
        WakeCard(app = app)
        UnlockCard(app = app)
        options.forEach { opt ->
            Button(
                onClick = { pending = opt },
                enabled = !exec.busy && api != null,
                modifier = Modifier.fillMaxWidth().heightIn(min = 60.dp),
                colors = ButtonDefaults.buttonColors(
                    containerColor = opt.color.copy(alpha = 0.2f),
                    contentColor = opt.color,
                ),
            ) {
                Text(opt.label, style = MaterialTheme.typography.titleLarge)
            }
        }

        Spacer(Modifier.height(4.dp))
        PandaCard(
            title = "NO SUSPENDER",
            accent = if (inhibited) LocalPandaColors.current.green
                     else MaterialTheme.colorScheme.primary,
            highlight = inhibited,
        ) {
            Text(
                if (inhibited) "Activo: el PC no se suspenderá aunque quede sin uso."
                else "Evita que el PC se suspenda solo, por ejemplo mientras descarga algo.",
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
            Spacer(Modifier.height(8.dp))
            Button(
                onClick = {
                    val target = !inhibited
                    exec.run(if (target) "Impedir la suspensión" else "Permitir la suspensión") {
                        it.setInhibit(target)
                    }
                    scope.launch { kotlinx.coroutines.delay(300); inhibitRefresh++ }
                },
                enabled = !exec.busy && api != null,
                modifier = Modifier.fillMaxWidth(),
                colors = ButtonDefaults.buttonColors(
                    containerColor = (if (inhibited) LocalPandaColors.current.green
                                      else LocalPandaColors.current.cyan).copy(alpha = 0.2f),
                    contentColor = if (inhibited) LocalPandaColors.current.green
                                   else LocalPandaColors.current.cyan,
                ),
            ) { Text(if (inhibited) "Desactivar" else "Activar") }
        }

        Spacer(Modifier.height(12.dp))
        ActionResultBanner(exec)
    }

    pending?.let { opt ->
        ConfirmDialog(
            title = "¿${opt.label} el PC?",
            message = opt.confirmText,
            confirmLabel = opt.label,
            onConfirm = {
                exec.run(opt.label) { it.powerAction(opt.action) }
                pending = null
            },
            onDismiss = { pending = null },
        )
    }
}
