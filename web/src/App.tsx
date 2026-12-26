import './App.css'
import Viewer from "./Viewer";
import { createBrowserRouter, RouterProvider, useLocation } from "react-router-dom";
import axios from "axios";
import { Album, customEncodeURI, generatePath, MEDIA_PAGE_SIZE, Mode, RANDOM_BATCH_SIZE, resp2Image } from "./dto";
import RootLayout from "./layouts/RootLayout.tsx";



function ViewerWithKey() {
  const location = useLocation();
  return <Viewer key={location.pathname + location.search} />
}

function parseMode(raw: string | null): Mode {
  if (raw === 'album' || raw === 'image' || raw === 'random') {
    return raw
  }
  // Legacy ?mode=explore bookmarks and unknown modes fall back to album.
  return 'album'
}

const router = createBrowserRouter([
  {
    path: "*",
    element: <RootLayout>
      <ViewerWithKey />
    </RootLayout>,
    loader: async ({ request, params }) => {
      const searchParams = new URL(request.url).searchParams;
      const mode = parseMode(searchParams.get("mode"))
      const url = customEncodeURI((params['*'] ?? ''))
      const requestMode = mode === 'image' ? 'media' : (mode === 'random' ? 'random' : 'album')
      const query = mode === 'image'
        ? `?limit=${MEDIA_PAGE_SIZE}`
        : (mode === 'random' ? `?count=${RANDOM_BATCH_SIZE}` : '')
      const resp = await axios.get(`/api/${requestMode}/${url}${query}`, {});
      const images = resp2Image(resp.data as never, requestMode);
      return {
        module: 'viewer',
        data: new Album(mode, generatePath(url), images, mode === 'image' ? resp.data.total : undefined)
      }
    }
  }
])
  ;

function App() {
  return <RouterProvider router={router} />
}

export default App
