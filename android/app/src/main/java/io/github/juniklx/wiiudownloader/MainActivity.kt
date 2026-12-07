package io.github.juniklx.wiiudownloader

import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import io.github.juniklx.wiiudownloader.bridge.Bridge

class MainActivity : ComponentActivity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)

        // Calling into the generated gomobile binding verifies that the AAR
        // and its ARM64 native library were packaged and loaded successfully.
        val core = Bridge.newEngine()

        setContent {
            MaterialTheme {
                Surface(modifier = Modifier.fillMaxSize()) {
                    BridgeStatus(
                        version = remember { core.version() },
                        catalogCount = remember { core.catalogCount() },
                        catalogLoaded = remember { core.catalogLoaded() }
                    )
                }
            }
        }
    }
}

@Composable
private fun BridgeStatus(
    version: String,
    catalogCount: Long,
    catalogLoaded: Boolean
) {
    Column(
        modifier = Modifier
            .fillMaxSize()
            .padding(24.dp),
        verticalArrangement = Arrangement.Center,
        horizontalAlignment = Alignment.Start
    ) {
        Text(
            text = "WiiUDownloader Android",
            style = MaterialTheme.typography.headlineMedium
        )
        Spacer(modifier = Modifier.height(16.dp))
        Text("Ponte Go–Kotlin carregada")
        Text("Versão da ponte: $version")
        Text("Catálogo carregado: ${if (catalogLoaded) "sim" else "não"}")
        Text("Títulos disponíveis: $catalogCount")
        Spacer(modifier = Modifier.height(16.dp))
        Text(
            text = "Aplicativo de teste. A interface e os downloads ainda serão implementados.",
            style = MaterialTheme.typography.bodyMedium
        )
    }
}
