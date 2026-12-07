package io.github.juniklx.wiiudownloader

import android.os.Bundle
import android.os.Environment
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.Button
import androidx.compose.material3.Card
import androidx.compose.material3.Checkbox
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.FilterChip
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import io.github.juniklx.wiiudownloader.bridge.Bridge
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import org.json.JSONArray
import org.json.JSONObject
import java.io.File

private const val MAX_RESULTS = 5000

private data class TitleItem(
    val name: String,
    val titleId: String,
    val regionName: String,
    val categoryName: String,
    val kind: String,
    val version: Int
)

private data class CatalogResult(
    val items: List<TitleItem> = emptyList(),
    val error: String? = null,
    val loading: Boolean = true
)

private data class QueueItem(
    val titleId: String,
    val name: String,
    val version: Int,
    val state: String,
    val error: String
)

private data class QueueSnapshot(
    val items: List<QueueItem> = emptyList(),
    val running: Boolean = false,
    val paused: Boolean = false,
    val cancelled: Boolean = false,
    val currentTitle: String = "",
    val currentFile: String = "",
    val bytesDownloaded: Long = 0,
    val bytesTotal: Long = 0
)

class MainActivity : ComponentActivity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        val core = Bridge.newEngine()
        val downloadDirectory = File(
            getExternalFilesDir(Environment.DIRECTORY_DOWNLOADS) ?: filesDir,
            "WiiUDownloader"
        ).absolutePath

        setContent {
            MaterialTheme {
                Surface(modifier = Modifier.fillMaxSize()) {
                    CatalogScreen(
                        version = core.version(),
                        catalogCount = core.catalogCount().toInt(),
                        catalogLoaded = core.catalogLoaded(),
                        downloadDirectory = downloadDirectory,
                        search = { query, category, regionMask ->
                            core.searchTitles(query, category, regionMask, MAX_RESULTS)
                        },
                        addToQueue = { idsJson -> core.addToQueue(idsJson) },
                        queueJson = { core.queueJSON() },
                        startDownloads = { path -> core.startDownloads(path) },
                        pauseDownloads = { core.pauseDownloads() },
                        resumeDownloads = { core.resumeDownloads() },
                        cancelDownloads = { core.cancelDownloads() },
                        clearCompletedQueue = { core.clearCompletedQueue() }
                    )
                }
            }
        }
    }
}

@Composable
private fun CatalogScreen(
    version: String,
    catalogCount: Int,
    catalogLoaded: Boolean,
    downloadDirectory: String,
    search: (String, Int, Int) -> String,
    addToQueue: (String) -> Unit,
    queueJson: () -> String,
    startDownloads: (String) -> Unit,
    pauseDownloads: () -> Unit,
    resumeDownloads: () -> Unit,
    cancelDownloads: () -> Unit,
    clearCompletedQueue: () -> Unit
) {
    var query by remember { mutableStateOf("") }
    var selectedCategory by remember { mutableStateOf(-1) }
    var selectedRegion by remember { mutableStateOf(0) }
    var selectedTitles by remember { mutableStateOf(setOf<String>()) }
    var result by remember { mutableStateOf(CatalogResult(loading = catalogLoaded)) }
    var queue by remember { mutableStateOf(QueueSnapshot()) }
    var transferMessage by remember { mutableStateOf<String?>(null) }
    val scope = rememberCoroutineScope()

    LaunchedEffect(query, selectedCategory, selectedRegion, catalogLoaded) {
        if (!catalogLoaded) {
            result = CatalogResult(error = "O catálogo Go não foi inicializado.", loading = false)
            return@LaunchedEffect
        }
        result = result.copy(loading = true, error = null)
        delay(250)
        result = try {
            val json = withContext(Dispatchers.IO) {
                search(query.trim(), selectedCategory, selectedRegion)
            }
            CatalogResult(items = parseTitles(json), loading = false)
        } catch (error: Exception) {
            CatalogResult(error = error.message ?: "Falha ao consultar o catálogo.", loading = false)
        }
    }

    LaunchedEffect(Unit) {
        while (true) {
            queue = try { parseQueue(queueJson()) } catch (_: Exception) { queue }
            delay(500)
        }
    }

    Scaffold { innerPadding ->
        Column(
            modifier = Modifier.fillMaxSize().padding(innerPadding).padding(horizontal = 16.dp, vertical = 12.dp)
        ) {
            Text("WiiUDownloader", style = MaterialTheme.typography.headlineMedium)
            Text(
                text = if (catalogLoaded) "$catalogCount títulos no catálogo" else "Catálogo indisponível",
                style = MaterialTheme.typography.bodyMedium,
                color = MaterialTheme.colorScheme.onSurfaceVariant
            )
            Text("Ponte Go $version · Android ARM64", style = MaterialTheme.typography.labelSmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant)
            Spacer(modifier = Modifier.height(12.dp))

            OutlinedTextField(
                value = query, onValueChange = { query = it }, modifier = Modifier.fillMaxWidth(),
                label = { Text("Pesquisar título ou Title ID") },
                placeholder = { Text("Ex.: Mario ou 0005000010101...") }, singleLine = true
            )

            Spacer(modifier = Modifier.height(8.dp))
            Text("Categoria", style = MaterialTheme.typography.titleSmall)
            Row(modifier = Modifier.horizontalScroll(rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                CategoryFilter("Todos", -1, selectedCategory) { selectedCategory = it }
                CategoryFilter("Jogos", 0, selectedCategory) { selectedCategory = it }
                CategoryFilter("Updates", 1, selectedCategory) { selectedCategory = it }
                CategoryFilter("DLC", 2, selectedCategory) { selectedCategory = it }
                CategoryFilter("Demos", 3, selectedCategory) { selectedCategory = it }
            }

            Spacer(modifier = Modifier.height(6.dp))
            Text("Região", style = MaterialTheme.typography.titleSmall)
            Row(modifier = Modifier.horizontalScroll(rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                RegionFilter("Todas", 0, selectedRegion) { selectedRegion = it }
                RegionFilter("USA", 0x02, selectedRegion) { selectedRegion = it }
                RegionFilter("Europa", 0x04, selectedRegion) { selectedRegion = it }
                RegionFilter("Japão", 0x01, selectedRegion) { selectedRegion = it }
            }

            Spacer(modifier = Modifier.height(10.dp))
            Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween) {
                Text("Resultados", style = MaterialTheme.typography.titleMedium)
                Text("${selectedTitles.size} selecionados", style = MaterialTheme.typography.labelLarge)
                Text(if (result.loading) "Buscando…" else "${result.items.size} encontrados",
                    style = MaterialTheme.typography.labelLarge)
            }

            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                Button(
                    enabled = selectedTitles.isNotEmpty() && !queue.running,
                    onClick = {
                        scope.launch {
                            transferMessage = try {
                                withContext(Dispatchers.IO) { addToQueue(JSONArray(selectedTitles.toList()).toString()) }
                                selectedTitles = emptySet()
                                null
                            } catch (error: Exception) {
                                error.message ?: "Não foi possível adicionar à fila."
                            }
                            queue = parseQueue(queueJson())
                        }
                    }
                ) { Text("Adicionar à fila") }

                OutlinedButton(
                    enabled = queue.items.any { it.state == "queued" || it.state == "failed" || it.state == "cancelled" } && !queue.running,
                    onClick = {
                        scope.launch {
                            transferMessage = try {
                                withContext(Dispatchers.IO) { startDownloads(downloadDirectory) }
                                null
                            } catch (error: Exception) {
                                error.message ?: "Falha ao iniciar as transferências."
                            }
                            queue = parseQueue(queueJson())
                        }
                    }
                ) { Text("Iniciar downloads") }
            }

            QueuePanel(
                queue = queue,
                message = transferMessage,
                onPauseResume = { if (queue.paused) resumeDownloads() else pauseDownloads() },
                onCancel = { cancelDownloads() },
                onClear = {
                    scope.launch {
                        transferMessage = try {
                            withContext(Dispatchers.IO) { clearCompletedQueue() }
                            null
                        } catch (error: Exception) {
                            error.message ?: "Não foi possível limpar a fila."
                        }
                        queue = parseQueue(queueJson())
                    }
                }
            )

            when {
                result.loading -> {
                    Spacer(modifier = Modifier.height(12.dp))
                    CircularProgressIndicator()
                }
                result.error != null -> Text(result.error.orEmpty(), color = MaterialTheme.colorScheme.error,
                    modifier = Modifier.padding(vertical = 12.dp))
                result.items.isEmpty() -> Text("Nenhum título corresponde à pesquisa.",
                    modifier = Modifier.padding(vertical = 12.dp))
                else -> LazyColumn(modifier = Modifier.fillMaxSize(),
                    verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    items(result.items, key = { it.titleId }) { title ->
                        TitleCard(title, selectedTitles.contains(title.titleId)) { checked ->
                            selectedTitles = if (checked) selectedTitles + title.titleId else selectedTitles - title.titleId
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun QueuePanel(
    queue: QueueSnapshot,
    message: String?,
    onPauseResume: () -> Unit,
    onCancel: () -> Unit,
    onClear: () -> Unit
) {
    Card(modifier = Modifier.fillMaxWidth(),
        colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surfaceContainerLow)) {
        Column(modifier = Modifier.padding(10.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
            Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween) {
                Text("Fila de transferências", style = MaterialTheme.typography.titleSmall)
                Text("${queue.items.size} títulos", style = MaterialTheme.typography.labelMedium)
            }
            if (queue.running || queue.bytesTotal > 0) {
                val fraction = if (queue.bytesTotal > 0)
                    (queue.bytesDownloaded.toFloat() / queue.bytesTotal.toFloat()).coerceIn(0f, 1f) else 0f
                LinearProgressIndicator(progress = fraction, modifier = Modifier.fillMaxWidth())
                Text(buildString {
                    if (queue.currentTitle.isNotBlank()) append(queue.currentTitle)
                    if (queue.currentFile.isNotBlank()) {
                        if (isNotEmpty()) append(" · ")
                        append(queue.currentFile)
                    }
                    append(" · ${formatBytes(queue.bytesDownloaded)} / ${formatBytes(queue.bytesTotal)}")
                }, style = MaterialTheme.typography.bodySmall)
            }
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                OutlinedButton(enabled = queue.running, onClick = onPauseResume) {
                    Text(if (queue.paused) "Retomar" else "Pausar")
                }
                OutlinedButton(enabled = queue.running, onClick = onCancel) { Text("Cancelar") }
                OutlinedButton(enabled = !queue.running && queue.items.any { it.state == "done" }, onClick = onClear) {
                    Text("Limpar concluídos")
                }
            }
            queue.items.takeLast(4).forEach { item ->
                Text("${item.name} · ${item.stateLabel()}", style = MaterialTheme.typography.bodySmall)
                if (item.error.isNotBlank()) Text(item.error, color = MaterialTheme.colorScheme.error,
                    style = MaterialTheme.typography.labelSmall)
            }
            if (!queue.running && queue.items.isEmpty()) Text("Nenhum título na fila.", style = MaterialTheme.typography.bodySmall)
            if (message != null) Text(message, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall)
        }
    }
}

private fun QueueItem.stateLabel(): String = when (state) {
    "queued" -> "Na fila"
    "downloading" -> "Baixando"
    "done" -> "Concluído"
    "failed" -> "Falhou"
    "cancelled" -> "Interrompido (retomável)"
    else -> state
}

private fun formatBytes(value: Long): String {
    if (value < 1024) return "$value B"
    val units = listOf("KB", "MB", "GB", "TB")
    var amount = value.toDouble()
    var unit = "B"
    for (next in units) {
        amount /= 1024.0
        unit = next
        if (amount < 1024.0 || next == "TB") break
    }
    return String.format("%.1f %s", amount, unit)
}

@Composable
private fun CategoryFilter(label: String, value: Int, selected: Int, onSelect: (Int) -> Unit) {
    FilterChip(selected = selected == value, onClick = { onSelect(value) }, label = { Text(label) })
}

@Composable
private fun RegionFilter(label: String, value: Int, selected: Int, onSelect: (Int) -> Unit) {
    FilterChip(selected = selected == value, onClick = { onSelect(value) }, label = { Text(label) })
}

@Composable
private fun TitleCard(title: TitleItem, selected: Boolean, onSelectionChanged: (Boolean) -> Unit) {
    Card(modifier = Modifier.fillMaxWidth(),
        colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surfaceContainerLow)) {
        Row(modifier = Modifier.padding(12.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            Checkbox(checked = selected, onCheckedChange = onSelectionChanged)
            Column(modifier = Modifier.weight(1f)) {
                Text(title.name, style = MaterialTheme.typography.titleSmall)
                Spacer(modifier = Modifier.height(4.dp))
                Text("Title ID: ${title.titleId}", style = MaterialTheme.typography.bodySmall)
                val versionLabel = if (title.version == 0) "Mais recente" else "versão ${title.version}"
                Text("${title.categoryName} · ${title.regionName} · $versionLabel",
                    style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
                Text(title.kind, style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
        }
    }
}

private fun parseTitles(json: String): List<TitleItem> {
    val array = JSONArray(json)
    return buildList(array.length()) {
        for (index in 0 until array.length()) {
            val item = array.getJSONObject(index)
            add(TitleItem(
                name = item.optString("name"),
                titleId = item.optString("titleId"),
                regionName = item.optString("regionName", "Unknown"),
                categoryName = item.optString("categoryName", "Unknown"),
                kind = item.optString("kind", "Unknown"),
                version = item.optInt("version")
            ))
        }
    }
}

private fun parseQueue(json: String): QueueSnapshot {
    val root = JSONObject(json)
    val array = root.optJSONArray("items") ?: JSONArray()
    val items = buildList(array.length()) {
        for (index in 0 until array.length()) {
            val item = array.getJSONObject(index)
            add(QueueItem(
                titleId = item.optString("titleId"),
                name = item.optString("name"),
                version = item.optInt("version"),
                state = item.optString("state", "queued"),
                error = item.optString("error")
            ))
        }
    }
    return QueueSnapshot(
        items = items,
        running = root.optBoolean("running"),
        paused = root.optBoolean("paused"),
        cancelled = root.optBoolean("cancelled"),
        currentTitle = root.optString("currentTitle"),
        currentFile = root.optString("currentFile"),
        bytesDownloaded = root.optLong("bytesDownloaded"),
        bytesTotal = root.optLong("bytesTotal")
    )
}
