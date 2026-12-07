package io.github.juniklx.wiiudownloader

import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.Card
import androidx.compose.material3.Checkbox
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.FilterChip
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import io.github.juniklx.wiiudownloader.bridge.Bridge
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.withContext
import org.json.JSONArray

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

class MainActivity : ComponentActivity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)

        // The embedded Go database is initialized when the native library loads.
        val core = Bridge.newEngine()
        setContent {
            MaterialTheme {
                Surface(modifier = Modifier.fillMaxSize()) {
                    CatalogScreen(
                        version = core.version(),
                        catalogCount = core.catalogCount().toInt(),
                        catalogLoaded = core.catalogLoaded(),
                        search = { query, category, regionMask ->
                            core.searchTitles(query, category, regionMask, MAX_RESULTS)
                        }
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
    search: (String, Int, Int) -> String
) {
    var query by remember { mutableStateOf("") }
    var selectedCategory by remember { mutableStateOf(-1) }
    var selectedRegion by remember { mutableStateOf(0) }
    var selectedTitles by remember { mutableStateOf(setOf<String>()) }
    var result by remember {
        mutableStateOf(CatalogResult(loading = catalogLoaded))
    }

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
            CatalogResult(
                error = error.message ?: "Falha ao consultar o catálogo.",
                loading = false
            )
        }
    }

    Scaffold { innerPadding ->
        Column(
            modifier = Modifier
                .fillMaxSize()
                .padding(innerPadding)
                .padding(horizontal = 16.dp, vertical = 12.dp)
        ) {
            Text(
                text = "WiiUDownloader",
                style = MaterialTheme.typography.headlineMedium
            )
            Text(
                text = if (catalogLoaded) "$catalogCount títulos no catálogo" else "Catálogo indisponível",
                style = MaterialTheme.typography.bodyMedium,
                color = MaterialTheme.colorScheme.onSurfaceVariant
            )
            Text(
                text = "Ponte Go $version · Android ARM64",
                style = MaterialTheme.typography.labelSmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant
            )
            Spacer(modifier = Modifier.height(16.dp))

            OutlinedTextField(
                value = query,
                onValueChange = { query = it },
                modifier = Modifier.fillMaxWidth(),
                label = { Text("Pesquisar título ou Title ID") },
                placeholder = { Text("Ex.: Mario ou 0005000010101...") },
                singleLine = true
            )

            Spacer(modifier = Modifier.height(12.dp))
            Text("Categoria", style = MaterialTheme.typography.titleSmall)
            Row(
                modifier = Modifier.horizontalScroll(rememberScrollState()),
                horizontalArrangement = Arrangement.spacedBy(8.dp)
            ) {
                CategoryFilter("Todos", -1, selectedCategory) { selectedCategory = it }
                CategoryFilter("Jogos", 0, selectedCategory) { selectedCategory = it }
                CategoryFilter("Updates", 1, selectedCategory) { selectedCategory = it }
                CategoryFilter("DLC", 2, selectedCategory) { selectedCategory = it }
                CategoryFilter("Demos", 3, selectedCategory) { selectedCategory = it }
            }

            Spacer(modifier = Modifier.height(8.dp))
            Text("Região", style = MaterialTheme.typography.titleSmall)
            Row(
                modifier = Modifier.horizontalScroll(rememberScrollState()),
                horizontalArrangement = Arrangement.spacedBy(8.dp)
            ) {
                RegionFilter("Todas", 0, selectedRegion) { selectedRegion = it }
                RegionFilter("USA", 0x02, selectedRegion) { selectedRegion = it }
                RegionFilter("Europa", 0x04, selectedRegion) { selectedRegion = it }
                RegionFilter("Japão", 0x01, selectedRegion) { selectedRegion = it }
            }

            Spacer(modifier = Modifier.height(12.dp))
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween
            ) {
                Text("Resultados", style = MaterialTheme.typography.titleMedium)
                Text("${selectedTitles.size} selecionados", style = MaterialTheme.typography.labelLarge)
                Text(
                    text = if (result.loading) "Buscando…" else "${result.items.size} encontrados",
                    style = MaterialTheme.typography.labelLarge
                )
            }

            when {
                result.loading -> {
                    Spacer(modifier = Modifier.height(20.dp))
                    CircularProgressIndicator()
                }
                result.error != null -> {
                    val errorMessage = result.error.orEmpty()
                    Text(
                        text = errorMessage,
                        color = MaterialTheme.colorScheme.error,
                        modifier = Modifier.padding(vertical = 12.dp)
                    )
                }
                result.items.isEmpty() -> {
                    Text(
                        text = "Nenhum título corresponde à pesquisa.",
                        modifier = Modifier.padding(vertical = 16.dp)
                    )
                }
                else -> {
                    LazyColumn(
                        modifier = Modifier.fillMaxSize(),
                        verticalArrangement = Arrangement.spacedBy(8.dp)
                    ) {
                        items(result.items, key = { it.titleId }) { title ->
                            TitleCard(title, selectedTitles.contains(title.titleId)) { checked -> selectedTitles = if (checked) selectedTitles + title.titleId else selectedTitles - title.titleId }
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun CategoryFilter(
    label: String,
    value: Int,
    selected: Int,
    onSelect: (Int) -> Unit
) {
    FilterChip(
        selected = selected == value,
        onClick = { onSelect(value) },
        label = { Text(label) }
    )
}

@Composable
private fun RegionFilter(
    label: String,
    value: Int,
    selected: Int,
    onSelect: (Int) -> Unit
) {
    FilterChip(
        selected = selected == value,
        onClick = { onSelect(value) },
        label = { Text(label) }
    )
}

@Composable
private fun TitleCard(title: TitleItem, selected: Boolean, onSelectionChanged: (Boolean) -> Unit) {
    Card(
        modifier = Modifier.fillMaxWidth(),
        colors = CardDefaults.cardColors(
            containerColor = MaterialTheme.colorScheme.surfaceContainerLow
        )
    ) {
        Row(modifier = Modifier.padding(12.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            Checkbox(checked = selected, onCheckedChange = onSelectionChanged)
            Column(modifier = Modifier.weight(1f)) {
            Text(title.name, style = MaterialTheme.typography.titleSmall)
            Spacer(modifier = Modifier.height(4.dp))
            Text(
                text = "Title ID: ${title.titleId}",
                style = MaterialTheme.typography.bodySmall
            )
            val versionLabel = if (title.version == 0) {
                "Mais recente"
            } else {
                "versão ${title.version}"
            }
            Text(
                text = "${title.categoryName} · ${title.regionName} · $versionLabel",
                style = MaterialTheme.typography.labelMedium,
                color = MaterialTheme.colorScheme.onSurfaceVariant
            )
            Text(
                text = title.kind,
                style = MaterialTheme.typography.labelSmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant
            )
            }
        }
    }
}

private fun parseTitles(json: String): List<TitleItem> {
    val array = JSONArray(json)
    return buildList(array.length()) {
        for (index in 0 until array.length()) {
            val item = array.getJSONObject(index)
            add(
                TitleItem(
                    name = item.optString("name"),
                    titleId = item.optString("titleId"),
                    regionName = item.optString("regionName", "Unknown"),
                    categoryName = item.optString("categoryName", "Unknown"),
                    kind = item.optString("kind", "Unknown"),
                    version = item.optInt("version")
                )
            )
        }
    }
}
