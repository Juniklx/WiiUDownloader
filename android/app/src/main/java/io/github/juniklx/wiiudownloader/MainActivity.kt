package io.github.juniklx.wiiudownloader

import android.os.Bundle
import android.os.Build
import android.content.Intent
import android.provider.Settings
import android.system.Os
import android.system.ErrnoException
import android.content.Context
import android.net.Uri
import androidx.documentfile.provider.DocumentFile
import android.os.Environment
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.activity.compose.BackHandler
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.ui.platform.LocalContext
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
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.TextButton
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
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.ensureActive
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
    val bytesTotal: Long = 0,
    val bytesPerSecond: Long = 0,
    val connections: Int = 4,
    val segmented: Boolean = false,
    val chunkMiB: Int = 16,
    val occupiedSlots: Int = 0,
    val networkBps: Long = 0,
    val writeBps: Long = 0,
    val peakBps: Long = 0,
    val readSeconds: Double = 0.0,
    val writeSeconds: Double = 0.0,
    val verifySeconds: Double = 0.0,
    val journalSeconds: Double = 0.0,
    val serviceError: String = ""
)

class MainActivity : ComponentActivity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        val core = DownloadRuntime.core
        val downloadDirectory = File(
            getExternalFilesDir(Environment.DIRECTORY_DOWNLOADS) ?: filesDir,
            "WiiUDownloader"
        ).absolutePath

        setContent {
            MaterialTheme {
                Surface(modifier = Modifier.fillMaxSize()) {
                    var showConverter by remember { mutableStateOf(false) }
                    if (showConverter) {
                        LocalConversionScreen(
                            downloadDirectory = downloadDirectory,
                            queueJson = { core.queueJSON() },
                            convert = { source, output, format -> core.convertLocalTitle(source, output, format) },
                            onBack = { showConverter = false }
                        )
                    } else CatalogScreen(
                        version = core.version(),
                        catalogCount = core.catalogCount().toInt(),
                        catalogLoaded = core.catalogLoaded(),
                        downloadDirectory = downloadDirectory,
                        search = { query, category, regionMask ->
                            core.searchTitles(query, category, regionMask, MAX_RESULTS)
                        },
                        addToQueue = { idsJson -> core.addToQueue(idsJson) },
                        queueJson = { core.queueJSON() },
                        startDownloads = { path, connections, segmented, chunkMiB ->
                            DownloadRuntime.start(this@MainActivity, path, connections, segmented, chunkMiB)
                            if (Build.VERSION.SDK_INT >= 33 &&
                                checkSelfPermission(android.Manifest.permission.POST_NOTIFICATIONS) != android.content.pm.PackageManager.PERMISSION_GRANTED &&
                                !getPreferences(Context.MODE_PRIVATE).getBoolean("download_notifications_asked", false)) {
                                getPreferences(Context.MODE_PRIVATE).edit().putBoolean("download_notifications_asked", true).apply()
                                requestPermissions(arrayOf(android.Manifest.permission.POST_NOTIFICATIONS), 401)
                            }
                        },
                        pauseDownloads = { core.pauseDownloads() },
                        resumeDownloads = { core.resumeDownloads() },
                        cancelDownloads = { core.cancelDownloads() },
                        clearCompletedQueue = { core.clearCompletedQueue() },
                        onOpenConverter = { showConverter = true }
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
    startDownloads: (String, Int, Boolean, Int) -> Unit,
    pauseDownloads: () -> Unit,
    resumeDownloads: () -> Unit,
    cancelDownloads: () -> Unit,
    clearCompletedQueue: () -> Unit,
    onOpenConverter: () -> Unit
) {
    var query by remember { mutableStateOf("") }
    var selectedCategory by remember { mutableStateOf(-1) }
    var selectedRegion by remember { mutableStateOf(0) }
    var selectedTitles by remember { mutableStateOf(setOf<String>()) }
    var result by remember { mutableStateOf(CatalogResult(loading = catalogLoaded)) }
    var queue by remember { mutableStateOf(QueueSnapshot()) }
    var transferMessage by remember { mutableStateOf<String?>(null) }
    val preferences = LocalContext.current.getSharedPreferences("download_settings", Context.MODE_PRIVATE)
    var connections by remember { mutableStateOf(normalizeDownloadConnections(preferences.getInt("connections", 4))) }
    var segmented by remember { mutableStateOf(preferences.getBoolean("segmented", true)) }
    var chunkMiB by remember { mutableStateOf(normalizeRangeChunk(preferences.getInt("chunk_mib", 16))) }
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
            OutlinedButton(enabled = !queue.running, onClick = onOpenConverter, modifier = Modifier.fillMaxWidth()) { Text("Conversor de arquivos · WUA / extraído") }
            Spacer(modifier = Modifier.height(8.dp))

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
                                startDownloads(downloadDirectory, connections, segmented, chunkMiB)
                                null
                            } catch (error: Exception) {
                                error.message ?: "Falha ao iniciar as transferências."
                            }
                            queue = parseQueue(queueJson())
                        }
                    }
                ) { Text("Iniciar downloads") }
            }

            Row(modifier = Modifier.horizontalScroll(rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                for (count in downloadConnectionOptions) {
                    FilterChip(selected = (if (queue.running) queue.connections else connections) == count,
                        enabled = !queue.running, onClick = {
                            connections = count
                            preferences.edit().putInt("connections", count).apply()
                        }, label = { Text(if (count >= 64) "$count · exp." else "$count conexões") })
                }
            }
            FilterChip(selected = if (queue.running) queue.segmented else segmented,
                enabled = !queue.running, onClick = {
                    segmented = !segmented
                    preferences.edit().putBoolean("segmented", segmented).apply()
                }, label = { Text("Download segmentado (HTTP Range)") })
            if (segmented || (queue.running && queue.segmented)) {
                Row(modifier = Modifier.horizontalScroll(rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                    for (size in rangeChunkOptions) {
                        FilterChip(selected = (if (queue.running) queue.chunkMiB else chunkMiB) == size,
                            enabled = !queue.running, onClick = {
                                chunkMiB = size
                                preferences.edit().putInt("chunk_mib", size).apply()
                            }, label = { Text("$size MiB") })
                    }
                }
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
    var showDiagnostics by remember { mutableStateOf(false) }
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
                if (queue.running) Text(formatDownloadSpeed(queue.bytesPerSecond) + " · " + queue.occupiedSlots + "/" + queue.connections + " slots", style = MaterialTheme.typography.bodyMedium)
                TextButton(onClick = { showDiagnostics = !showDiagnostics }) { Text(if (showDiagnostics) "Ocultar diagnóstico" else "Diagnóstico de transferência") }
                if (showDiagnostics) {
                    Text("Rede: " + formatDownloadSpeed(queue.networkBps) + "\nGravação: " + formatDownloadSpeed(queue.writeBps) + "\nPico: " + formatDownloadSpeed(queue.peakBps), style = MaterialTheme.typography.bodySmall)
                    Text(String.format(java.util.Locale("pt", "BR"), "Tempo acumulado dos workers (não tempo real):\nLeitura %.1fs · gravação %.1fs\nValidação %.1fs · journal Range %.1fs", queue.readSeconds, queue.writeSeconds, queue.verifySeconds, queue.journalSeconds), style = MaterialTheme.typography.labelSmall)
                    Text("Gravação inclui hash e, no modo convencional, journal. Métricas não medem a capacidade máxima do armazenamento.", style = MaterialTheme.typography.labelSmall)
                }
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
            if (queue.serviceError.isNotBlank()) Text(queue.serviceError, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall)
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
        running = root.optBoolean("running") || DownloadRuntime.starting,
        paused = root.optBoolean("paused"),
        cancelled = root.optBoolean("cancelled"),
        currentTitle = root.optString("currentTitle"),
        currentFile = root.optString("currentFile"),
        bytesDownloaded = root.optLong("bytesDownloaded"),
        bytesTotal = root.optLong("bytesTotal"),
        bytesPerSecond = root.optLong("bytesPerSecond"),
        connections = root.optInt("connections", 4),
        segmented = root.optBoolean("segmented"),
        chunkMiB = root.optInt("chunkMiB", 16),
        occupiedSlots = root.optInt("occupiedSlots"),
        networkBps = root.optLong("networkBps"),
        writeBps = root.optLong("writeBps"),
        peakBps = root.optLong("peakBps"),
        readSeconds = root.optDouble("readSeconds", 0.0),
        writeSeconds = root.optDouble("writeSeconds", 0.0),
        verifySeconds = root.optDouble("verifySeconds", 0.0),
        journalSeconds = root.optDouble("journalSeconds", 0.0),
        serviceError = DownloadRuntime.lastError
    )
}


private data class LocalBackup(val path: String, val name: String, val extracted: Boolean, val bytes: Long)
private data class ArchiveExport(val file: File, val move: Boolean)

private fun findLocalBackups(root: File): List<LocalBackup> {
    val folders = (root.listFiles()?.toList().orEmpty() +
        File(root, "Exportados").listFiles()?.toList().orEmpty())
    return folders.filter { it.isDirectory && !it.name.startsWith(".") }.mapNotNull { dir ->
        val extracted = File(dir, "code").isDirectory && File(dir, "content").isDirectory &&
            File(dir, "meta/meta.xml").isFile
        val nus = File(dir, "title.tmd").isFile && File(dir, "title.tik").isFile
        if (extracted || nus) LocalBackup(dir.absolutePath, dir.name, extracted, localTreeBytes(dir)) else null
    }.distinctBy { it.path }.sortedBy { it.name.lowercase() }
}

@Composable
private fun LocalConversionScreen(
    downloadDirectory: String,
    queueJson: () -> String,
    convert: (String, String, String) -> String,
    onBack: () -> Unit
) {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    val outputDirectory = remember(downloadDirectory) { File(downloadDirectory, "Exportados") }
    var backups by remember { mutableStateOf(emptyList<LocalBackup>()) }
    var selected by remember { mutableStateOf<LocalBackup?>(null) }
    var format by remember { mutableStateOf("wua") }
    var busy by remember { mutableStateOf(false) }
    var copying by remember { mutableStateOf(false) }
    var message by remember { mutableStateOf<String?>(null) }
    var resultPath by remember { mutableStateOf<String?>(null) }
    var archives by remember { mutableStateOf(emptyList<File>()) }
    var pendingFolderExport by remember { mutableStateOf<ArchiveExport?>(null) }
    var pendingFolderMove by remember { mutableStateOf<File?>(null) }
    var pendingDelete by remember { mutableStateOf<File?>(null) }
    var pendingMove by remember { mutableStateOf<File?>(null) }
    var freeBytes by remember { mutableStateOf(0L) }
    var progressText by remember { mutableStateOf<String?>(null) }

    suspend fun refresh() {
        val found = withContext(Dispatchers.IO) { findLocalBackups(File(downloadDirectory)) }
        freeBytes = withContext(Dispatchers.IO) { File(downloadDirectory).usableSpace }
        backups = found
        selected = found.firstOrNull { it.path == selected?.path } ?: found.firstOrNull()
        if (selected?.extracted == true) format = "wua"
        archives = withContext(Dispatchers.IO) {
            outputDirectory.listFiles()?.filter { it.isFile && it.extension.equals("wua", true) }
                ?.sortedBy { it.name.lowercase() }.orEmpty()
        }
    }

    val importBackup = rememberLauncherForActivityResult(ActivityResultContracts.OpenDocumentTree()) { uri ->
        if (uri != null) {
            copying = true
            message = null
            scope.launch {
                try {
                    val imported = withContext(Dispatchers.IO) {
                        if (parseQueue(queueJson()).running) error("Aguarde o término da transferência.")
                        importLocalBackup(context, uri, File(downloadDirectory))
                    }
                    refresh()
                    selected = backups.firstOrNull { it.path == imported.absolutePath }
                    if (selected?.extracted == true) format = "wua"
                    message = "Backup importado: ${imported.name}"
                } catch (error: Exception) {
                    message = "Falha na importação: ${error.message ?: "erro desconhecido"}"
                } finally { copying = false }
            }
        }
    }

    val saveExtracted = rememberLauncherForActivityResult(ActivityResultContracts.OpenDocumentTree()) { uri ->
        val request = pendingFolderExport
        pendingFolderExport = null
        if (uri != null && request != null) {
            copying = true
            message = null
            progressText = if (request.move) "Movendo (tentativa nativa; cópia se necessário)…" else "Exportando arquivos…"
            scope.launch {
                try {
                    val result = withContext(Dispatchers.IO) {
                        if (parseQueue(queueJson()).running) error("Aguarde o término da transferência.")
                        if (request.file.isDirectory) {
                            exportVerifiedFolder(context, request.file, outputDirectory, uri, request.move)
                        } else {
                            exportArchive(context, request.file, outputDirectory, uri, request.move)
                        }
                    }
                    message = result
                    if (request.move && !request.file.exists()) resultPath = null
                } catch (error: Exception) {
                    message = "Falha: ${error.message ?: "erro desconhecido"}"
                } finally {
                    copying = false
                    progressText = null
                    refresh()
                }
            }
        }
    }

    pendingFolderMove?.let { folder ->
        AlertDialog(
            onDismissRequest = { pendingFolderMove = null },
            title = { Text("Mover pasta extraída?") },
            text = { Text("Escolha uma pasta compartilhada. O aplicativo tentará mover diretamente. Se o Android bloquear, copiará os arquivos e conferirá os tamanhos antes de remover a origem. O backup NUS será preservado.") },
            confirmButton = {
                TextButton(onClick = {
                    pendingFolderMove = null
                    pendingFolderExport = ArchiveExport(folder, true)
                    saveExtracted.launch(null)
                }) { Text("Escolher destino") }
            },
            dismissButton = { TextButton(onClick = { pendingFolderMove = null }) { Text("Cancelar") } }
        )
    }

    pendingDelete?.let { archive ->
        AlertDialog(
            onDismissRequest = { pendingDelete = null },
            title = { Text("Excluir WUA do aplicativo?") },
            text = { Text("O arquivo ${archive.name} (${formatBytes(archive.length())}) será apagado do armazenamento do aplicativo. As cópias externas e a pasta NUS não serão alteradas.") },
            confirmButton = {
                TextButton(onClick = {
                    pendingDelete = null
                    copying = true
                    scope.launch {
                        try {
                            withContext(Dispatchers.IO) {
                                requireManagedArchive(archive, outputDirectory)
                                check(archive.delete()) { "Não foi possível excluir o arquivo." }
                            }
                            resultPath = null
                            message = "WUA excluído do aplicativo."
                            refresh()
                        } catch (error: Exception) {
                            message = "Falha ao excluir: ${error.message ?: "erro desconhecido"}"
                        } finally { copying = false }
                    }
                }) { Text("Excluir") }
            },
            dismissButton = { TextButton(onClick = { pendingDelete = null }) { Text("Cancelar") } }
        )
    }

    pendingMove?.let { archive ->
        AlertDialog(
            onDismissRequest = { pendingMove = null },
            title = { Text("Mover WUA?") },
            text = { Text("Escolha a pasta de destino. Tentaremos mover diretamente. Se não for permitido, será feita uma cópia com conferência de tamanho antes de remover a origem.") },
            confirmButton = {
                TextButton(onClick = {
                    pendingMove = null
                    pendingFolderExport = ArchiveExport(archive, true)
                    saveExtracted.launch(null)
                }) { Text("Escolher destino") }
            },
            dismissButton = { TextButton(onClick = { pendingMove = null }) { Text("Cancelar") } }
        )
    }

    LaunchedEffect(Unit) { refresh() }
    BackHandler(enabled = true) { if (!busy && !copying) onBack() }

    Scaffold { padding ->
        Column(modifier = Modifier.fillMaxSize().padding(padding).padding(16.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Text("Conversor local", style = MaterialTheme.typography.headlineSmall)
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                OutlinedButton(enabled = !busy && !copying, onClick = onBack) { Text("Voltar") }
                OutlinedButton(enabled = !busy && !copying, onClick = { scope.launch { refresh() } }) { Text("Atualizar") }
            }
            OutlinedButton(enabled = !busy && !copying, onClick = { importBackup.launch(null) }, modifier = Modifier.fillMaxWidth()) { Text("Importar pasta de jogo") }
            if (Build.VERSION.SDK_INT >= 30) {
                OutlinedButton(enabled = !busy && !copying, onClick = {
                    if (Environment.isExternalStorageManager()) {
                        message = "Acesso amplo já autorizado. O Android ainda pode bloquear algumas movimentações."
                    } else {
                        try {
                            context.startActivity(Intent(Settings.ACTION_MANAGE_APP_ALL_FILES_ACCESS_PERMISSION,
                                Uri.parse("package:" + context.packageName)))
                        } catch (_: Exception) {
                            message = "Permissão opcional indisponível. A cópia pelo seletor continua funcionando."
                        }
                    }
                }, modifier = Modifier.fillMaxWidth()) { Text("Permitir acesso amplo (movimento rápido)") }
            }
            Text("Escolha um backup Wii U disponível no armazenamento do aplicativo ou importe uma pasta externa.",
                style = MaterialTheme.typography.bodySmall)
            Text("Os arquivos originais são preservados. WUA a partir de NUS requer espaço temporário para extração e compactação.",
                style = MaterialTheme.typography.bodySmall)
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                FilterChip(selected = format == "wua", onClick = { format = "wua" },
                    enabled = !busy && !copying, label = { Text("WUA") })
                FilterChip(selected = format == "extracted", onClick = { format = "extracted" },
                    enabled = !busy && !copying && selected?.extracted != true,
                    label = { Text("Extraído (RPX)") })
            }
            Button(enabled = selected != null && !busy && !copying, onClick = {
                val source = selected ?: return@Button
                val chosenFormat = format
                busy = true
                message = null
                resultPath = null
                scope.launch {
                    try {
                        val path = withContext(Dispatchers.IO) {
                            if (parseQueue(queueJson()).running) error("Aguarde o término da transferência.")
                            convert(source.path, outputDirectory.absolutePath, chosenFormat)
                        }
                        resultPath = path
                        message = "Conversão concluída: ${File(path).name}"
                        refresh()
                    } catch (error: Exception) {
                        message = "Falha na conversão: ${error.message ?: "erro desconhecido"}"
                    } finally {
                        busy = false
                    }
                }
            }, modifier = Modifier.fillMaxWidth()) { Text("Converter arquivo local") }

            if (busy || copying) {
                LinearProgressIndicator(modifier = Modifier.fillMaxWidth())
                Text(if (busy) "Processando e verificando os arquivos…" else progressText ?: "Copiando arquivos…",
                    style = MaterialTheme.typography.bodySmall)
            }
            if (message != null) Text(message.orEmpty(), style = MaterialTheme.typography.bodySmall)
            if (resultPath != null) Text(resultPath.orEmpty(), style = MaterialTheme.typography.labelSmall)
            LazyColumn(modifier = Modifier.weight(1f).fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                item {
                    Text("Armazenamento", style = MaterialTheme.typography.titleMedium)
                    Text("NUS: ${formatBytes(backups.filter { !it.extracted }.sumOf { it.bytes })} · Extraído: ${formatBytes(backups.filter { it.extracted }.sumOf { it.bytes })}", style = MaterialTheme.typography.bodySmall)
                    Text("WUA: ${formatBytes(archives.sumOf { it.length() })} · Livre: ${formatBytes(freeBytes)}", style = MaterialTheme.typography.bodySmall)
                }
                item { Text("Backups locais", style = MaterialTheme.typography.titleMedium) }
                if (backups.isEmpty()) item { Text("Nenhuma pasta NUS ou extraída encontrada.") }
                items(backups, key = { it.path }) { backup ->
                    Card(modifier = Modifier.fillMaxWidth()) {
                        Row(modifier = Modifier.padding(8.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                            Checkbox(checked = selected?.path == backup.path, enabled = !busy && !copying,
                                onCheckedChange = { checked ->
                                    if (checked) {
                                        selected = backup
                                        if (backup.extracted) format = "wua"
                                    } else selected = null
                                })
                            Column(modifier = Modifier.weight(1f)) {
                                Text(backup.name, style = MaterialTheme.typography.bodyMedium)
                                Text((if (backup.extracted) "Extraído" else "NUS") + " · " + formatBytes(backup.bytes), style = MaterialTheme.typography.labelSmall)
                                if (backup.extracted && File(backup.path).parentFile == outputDirectory) {
                                    Text("Pasta convertida · code / content / meta", style = MaterialTheme.typography.labelSmall)
                                    Row(modifier = Modifier.horizontalScroll(rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                                        OutlinedButton(enabled = !busy && !copying, onClick = {
                                            pendingFolderExport = ArchiveExport(File(backup.path), false)
                                            saveExtracted.launch(null)
                                        }) { Text("Exportar pasta") }
                                        OutlinedButton(enabled = !busy && !copying, onClick = {
                                            pendingFolderMove = File(backup.path)
                                        }) { Text("Mover pasta") }
                                    }
                                }
                            }
                        }
                    }
                }
                item { Text("Arquivos WUA gerados", style = MaterialTheme.typography.titleMedium) }
                if (archives.isEmpty()) item { Text("Nenhum WUA exportado.") }
                items(archives, key = { it.absolutePath }) { archive ->
                    Card(modifier = Modifier.fillMaxWidth()) {
                        Column(modifier = Modifier.padding(8.dp)) {
                            Text(archive.name, style = MaterialTheme.typography.bodyMedium)
                            Text(formatBytes(archive.length()), style = MaterialTheme.typography.labelSmall)
                            Row(modifier = Modifier.horizontalScroll(rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                                OutlinedButton(enabled = !busy && !copying, onClick = {
                                    pendingFolderExport = ArchiveExport(archive, false)
                                    saveExtracted.launch(null)
                                }) { Text("Exportar") }
                                OutlinedButton(enabled = !busy && !copying, onClick = { pendingMove = archive }) { Text("Mover") }
                                OutlinedButton(enabled = !busy && !copying, onClick = { pendingDelete = archive }) { Text("Excluir") }
                            }
                        }
                    }
                }
            }
        }
    }
}


// Import through Android's Storage Access Framework; no broad storage permission.
// Copy into a fresh directory first, then publish only after all files are copied.
private fun importLocalBackup(context: Context, uri: Uri, root: File): File {
    val source = DocumentFile.fromTreeUri(context, uri) ?: error("Pasta indisponível.")
    check(source.isDirectory) { "Selecione a pasta do jogo." }
    fun validName(name: String?): String {
        check(!name.isNullOrBlank() && name != "." && name != ".." &&
            !name.contains('/') && !name.contains('\\') && !name.contains('\u0000')) {
            "Nome de arquivo inválido."
        }
        return name
    }
    val children = source.listFiles()
    val nus = children.any { it.name == "title.tmd" && it.isFile } &&
        children.any { it.name == "title.tik" && it.isFile }
    val extracted = listOf("code", "content", "meta").all { name ->
        children.any { it.name == name && it.isDirectory }
    } && children.firstOrNull { it.name == "meta" && it.isDirectory }
        ?.findFile("meta.xml")?.isFile == true
    check(nus || extracted) { "Selecione a própria pasta do jogo, com title.tmd/title.tik ou code/content/meta." }
    check(root.isDirectory || root.mkdirs()) { "Não foi possível criar o armazenamento interno." }
    val name = validName(source.name)
    val destination = File(root, name)
    check(!destination.exists()) { "Já existe uma pasta com esse nome. O backup não foi sobrescrito." }
    val stage = java.nio.file.Files.createTempDirectory(root.toPath(), ".import-").toFile()
    fun copyChildren(parent: DocumentFile, target: File, depth: Int) {
        check(depth <= 64) { "Estrutura de pastas profunda demais." }
        val names = HashSet<String>()
        for (child in parent.listFiles()) {
            val childName = validName(child.name)
            check(names.add(childName)) { "Nome de arquivo duplicado: $childName" }
            val out = File(target, childName)
            check(!out.exists()) { "Destino já existe: $childName" }
            when {
                child.isDirectory -> {
                    check(out.mkdir()) { "Não foi possível criar $childName." }
                    copyChildren(child, out, depth + 1)
                }
                child.isFile -> {
                    val expected = child.length()
                    val count = (context.contentResolver.openInputStream(child.uri)
                        ?: error("Não foi possível ler $childName.")).use { input ->
                        out.outputStream().use { output -> input.copyTo(output, 256 * 1024) }
                    }
                    check(expected <= 0 || expected == count) { "Cópia incompleta: $childName" }
                }
                else -> error("Tipo de arquivo não suportado: $childName")
            }
        }
    }
    try {
        copyChildren(source, stage, 0)
        check(!destination.exists() && stage.renameTo(destination)) { "Não foi possível finalizar a importação." }
        return destination
    } finally {
        if (stage.exists()) stage.deleteRecursively()
    }
}


private fun localTreeBytes(root: File): Long {
    return root.walkTopDown().onEnter { dir ->
        !java.nio.file.Files.isSymbolicLink(dir.toPath())
    }.filter { file -> file.isFile && !java.nio.file.Files.isSymbolicLink(file.toPath()) }
        .sumOf { it.length() }
}

private fun requireManagedArchive(file: File, directory: File) {
    check(!java.nio.file.Files.isSymbolicLink(file.toPath())) { "Link simbólico não permitido." }
    check(file.isFile && file.extension.equals("wua", true) &&
        file.canonicalFile.parentFile == directory.canonicalFile) { "Arquivo WUA fora da pasta gerenciada." }
}

// Resolve only the Android external-storage provider's primary tree.
// The SAF grant alone does not grant direct filesystem access.
private fun primarySharedParent(uri: Uri, output: File): File? {
    if (uri.authority != "com.android.externalstorage.documents") return null
    val id = runCatching { android.provider.DocumentsContract.getTreeDocumentId(uri) }.getOrNull()
        ?: return null
    if (!id.startsWith("primary:")) return null
    val root = Environment.getExternalStorageDirectory().canonicalFile
    val parent = File(root, id.substringAfter("primary:")).canonicalFile
    check(parent.toPath().startsWith(root.toPath())) { "Destino fora do armazenamento compartilhado." }
    val restricted = listOf(File(root, "Android/data"), File(root, "Android/obb"))
    check(restricted.none { parent.toPath().startsWith(it.canonicalFile.toPath()) } &&
        !parent.toPath().startsWith(output.canonicalFile.toPath())) { "Escolha uma pasta compartilhada fora de Android/data." }
    return parent
}

// Reserve the final name through SAF, then reuse that same document
// if Android refuses the native rename. Never create a second raw-path
// placeholder or require raw-path deletion before starting the fallback.
private fun requireEmptyReservation(source: File, dest: DocumentFile) {
    check(dest.name == source.name) { "Nome de destino diferente da origem." }
    if (source.isDirectory) {
        check(dest.isDirectory && dest.listFiles().isEmpty()) { "A pasta de destino não está vazia." }
    } else {
        check(dest.isFile && dest.length() == 0L) { "O arquivo de destino não está vazio." }
    }
}

private fun tryNativeMove(source: File, parent: File?, dest: DocumentFile): Boolean {
    if (parent == null || !parent.isDirectory) return false
    if (Build.VERSION.SDK_INT >= 30 && !Environment.isExternalStorageManager()) return false
    requireEmptyReservation(source, dest)
    val target = File(parent, source.name)
    check(target.canonicalFile != source.canonicalFile) { "O destino é a própria origem." }
    val documentId = runCatching { android.provider.DocumentsContract.getDocumentId(dest.uri) }.getOrNull()
        ?: return false
    if (dest.uri.authority != "com.android.externalstorage.documents" || !documentId.startsWith("primary:")) return false
    val resolved = File(Environment.getExternalStorageDirectory(), documentId.substringAfter("primary:")).canonicalFile
    if (resolved != target.canonicalFile || java.nio.file.Files.isSymbolicLink(target.toPath())) return false
    // The provider-created reservation must actually be visible in the raw
    // filesystem before attempting to replace it with a single native rename.
    if (source.isDirectory) {
        if (!target.isDirectory || target.list()?.isEmpty() != true) return false
    } else if (!target.isFile || target.length() != 0L) return false
    return try {
        Os.rename(source.absolutePath, target.absolutePath)
        true
    } catch (error: ErrnoException) {
        android.util.Log.i("WiiUDownloader", "Native move denied (errno=${error.errno}); using SAF reservation")
        check(source.exists()) { "Não foi possível confirmar o estado da origem." }
        requireEmptyReservation(source, dest)
        false
    } catch (_: SecurityException) {
        check(source.exists()) { "Não foi possível confirmar o estado da origem." }
        requireEmptyReservation(source, dest)
        false
    }
}

private suspend fun copySizedFile(context: Context, source: File, dest: DocumentFile, expected: Long) {
    val resolver = context.contentResolver
    val modified = source.lastModified()
    val buffer = ByteArray(1024 * 1024)
    var written = 0L
    (resolver.openOutputStream(dest.uri, "wt") ?: error("Não foi possível abrir ${source.name}")).use { out ->
        source.inputStream().use { input ->
            while (true) {
                currentCoroutineContext().ensureActive()
                val n = input.read(buffer)
                if (n < 0) break
                out.write(buffer, 0, n)
                written += n
            }
        }
        out.flush()
    }
    check(written == expected && source.length() == expected && source.lastModified() == modified &&
        dest.isFile && dest.length() == expected) { "Tamanho incorreto após cópia: ${source.name}" }
}

private fun createNamedDocument(parent: DocumentFile, name: String): DocumentFile {
    val created = parent.createFile("application/octet-stream", name)
        ?: error("Falha ao criar $name")
    try {
        if (created.name != name) {
            check(created.renameTo(name) && created.name == name) { "Nome de arquivo alterado: $name" }
        }
        return created
    } catch (error: Exception) {
        runCatching { created.delete() }
        throw error
    }
}

private suspend fun exportArchive(context: Context, source: File, output: File, uri: Uri, move: Boolean): String {
    requireManagedArchive(source, output)
    val parent = DocumentFile.fromTreeUri(context, uri) ?: error("Pasta de destino indisponível.")
    check(parent.isDirectory && parent.canWrite()) { "Escolha uma pasta com permissão de escrita." }
    check(parent.findFile(source.name) == null) { "Já existe um arquivo com esse nome no destino." }
    val directParent = primarySharedParent(uri, output)
    if (move) {
        check(directParent != null) { "Para mover, escolha o armazenamento interno compartilhado." }
    }
    val length = source.length()
    val modified = source.lastModified()
    val dest = createNamedDocument(parent, source.name)
    var complete = false
    try {
        requireEmptyReservation(source, dest)
        currentCoroutineContext().ensureActive()
        if (move && tryNativeMove(source, directParent, dest)) {
            complete = true
            return "WUA movido diretamente, sem cópia."
        }
        copySizedFile(context, source, dest, length)
        currentCoroutineContext().ensureActive()
        complete = true
    } finally {
        if (!complete && source.exists()) runCatching { dest.delete() }
    }
    if (!move) return "WUA exportado (tamanho conferido)."
    requireManagedArchive(source, output)
    check(source.length() == length && source.lastModified() == modified) { "O original mudou; a cópia foi mantida." }
    currentCoroutineContext().ensureActive()
    if (!source.delete()) return "Cópia concluída, mas o original não pôde ser excluído."
    return "WUA movido por cópia (movimentação direta indisponível)."
}


// Export only a completed extracted result directly beneath Exportados.
// SAF is used for shared storage; no root, shell or broad storage access.
private data class ExtractedEntry(val relative: String, val directory: Boolean, val size: Long, val modified: Long)

private fun requireManagedExtracted(source: File, output: File) {
    check(source.isDirectory && !java.nio.file.Files.isSymbolicLink(source.toPath()) &&
        source.canonicalFile.parentFile == output.canonicalFile && !source.name.startsWith(".")) {
        "Pasta extraída fora do diretório de conversão."
    }
    check(listOf("code", "content", "meta").all { File(source, it).isDirectory } &&
        File(source, "meta/meta.xml").isFile) { "Pasta extraída incompleta." }
    check(!File(source, "title.tmd").exists() && !File(source, "title.tik").exists()) {
        "Não é permitido mover o backup NUS por esta opção."
    }
}

private fun snapshotExtracted(source: File): List<ExtractedEntry> {
    val entries = mutableListOf<ExtractedEntry>()
    fun visit(dir: File, prefix: String, depth: Int) {
        check(depth <= 64) { "Estrutura profunda demais." }
        val children = dir.listFiles() ?: error("Não foi possível listar ${dir.name}.")
        for (child in children.sortedBy { it.name }) {
            check(!java.nio.file.Files.isSymbolicLink(child.toPath())) { "Link simbólico não permitido." }
            val relative = if (prefix.isEmpty()) child.name else "$prefix/${child.name}"
            check(child.isDirectory || child.isFile) { "Arquivo não suportado: $relative" }
            entries.add(ExtractedEntry(relative, child.isDirectory, if (child.isDirectory) 0L else child.length(), child.lastModified()))
            if (child.isDirectory) visit(child, relative, depth + 1)
        }
    }
    visit(source, "", 0)
    return entries
}

private suspend fun exportVerifiedFolder(context: Context, source: File, output: File, uri: Uri, move: Boolean): String {
    requireManagedExtracted(source, output)
    val parent = DocumentFile.fromTreeUri(context, uri) ?: error("Pasta de destino indisponível.")
    check(parent.isDirectory && parent.canWrite()) { "Escolha uma pasta com permissão de escrita." }

    val targetParent = primarySharedParent(uri, output)
    check(parent.findFile(source.name) == null) { "Já existe uma pasta com esse nome no destino. Escolha outra pasta." }
    if (move) {
        check(targetParent != null) { "Para mover, escolha uma pasta do armazenamento interno compartilhado." }
    }
    val dest = parent.createDirectory(source.name) ?: error("Não foi possível criar a pasta de destino.")
    var verified = false
    try {
        requireEmptyReservation(source, dest)
        currentCoroutineContext().ensureActive()
        if (move && tryNativeMove(source, targetParent, dest)) {
            verified = true
            return "Pasta extraída movida diretamente, sem cópia. Backup NUS preservado."
        }
        val entries = snapshotExtracted(source)
        val directories = mutableMapOf("" to dest)
        for (entry in entries) {
            currentCoroutineContext().ensureActive()
            val local = File(source, entry.relative)
            val name = local.name
            val parentKey = entry.relative.substringBeforeLast('/', "")
            val remoteParent = directories[parentKey] ?: error("Pasta pai ausente: $parentKey")
            if (entry.directory) {
                val child = remoteParent.createDirectory(name) ?: error("Falha ao criar ${entry.relative}")
                check(child.name == name) { "Nome de pasta alterado: ${entry.relative}" }
                directories[entry.relative] = child
            } else {
                val created = createNamedDocument(remoteParent, name)
                copySizedFile(context, local, created, entry.size)
            }
        }
        check(snapshotExtracted(source) == entries) { "A pasta original mudou durante a cópia." }
        currentCoroutineContext().ensureActive()
        verified = true
    } finally {
        if (!verified && source.exists()) {
            // Remove only the freshly created destination, never any pre-existing folder.
            runCatching { dest.delete() }
        }
    }
    if (!move) return "Pasta extraída exportada (tamanhos conferidos): ${source.name}"
    requireManagedExtracted(source, output)
    currentCoroutineContext().ensureActive()
    // Rename to an isolated cleanup path first. The verified external copy
    // is retained even if removal fails.
    val cleanup = File(output, ".moved-" + java.util.UUID.randomUUID().toString())
    if (!source.renameTo(cleanup)) return "Pasta exportada e verificada, mas o original não pôde ser movido."
    if (!cleanup.deleteRecursively()) return "Pasta movida e verificada; limpeza interna incompleta: ${cleanup.name}"
    return "Pasta extraída movida por cópia (movimentação direta indisponível). Backup NUS preservado."
}
